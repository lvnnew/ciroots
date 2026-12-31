package resolve

import (
	"context"
	"fmt"
	"path"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/bmatcuk/doublestar/v4"

	"github.com/lvnnew/ciroots/internal/snapshot"
	"github.com/lvnnew/ciroots/internal/version"
)

const (
	MaxIncludeDepth   = 100
	MaxNestedIncludes = 150 // GitLab nested include limit
	MaxFilesPerScan   = 50000
	DefaultCIPath     = ".gitlab-ci.yml"
)

// FileFetcher loads CI file bytes.
type FileFetcher interface {
	Fetch(ctx context.Context, project, filePath, ref string) (content []byte, sha string, err error)
	ListGlob(ctx context.Context, project, ref, pattern string) ([]string, error)
	RefKind(ctx context.Context, project, ref string) (kind, sha string, err error)
}

// VarResolver looks up a single referenced CI/CD variable (project/group).
// Implementations must fetch only the named key and must not persist unrelated values.
type VarResolver func(ctx context.Context, project, key string) (value string, ok bool)

// Options controls resolution.
type Options struct {
	FetchRemotes        bool
	KnownVars           map[string]string
	ResolveVar          VarResolver // opt-in: resolve referenced project/group CI variables
	BaseURL             string      // for predefined CI_SERVER_* / CI_API_V4_URL
	Concurrency         int
	OnProgress          func(msg string)
	RecordTemplatesOnly bool              // local mode: don't fetch gitlab-org templates
	DefaultBranches     map[string]string // project → default branch (for empty refs)
	ProjectIDs          map[string]int64  // path → numeric id (CI_PROJECT_ID)
}

// Engine builds a snapshot graph from root projects.
type Engine struct {
	Fetcher FileFetcher
	Opts    Options

	mu            sync.Mutex
	files         map[string]*snapshot.File
	parseByKey    map[string]*ParsedCI
	edges         []snapshot.Edge
	warnings      []string
	edgeSeq       int64
	visiting      map[string]int // resolve identity → depth (file + effective inputs)
	resolved      map[string]struct{}
	fileCount     int
	includeCounts map[string]int // root project path → nested include count
	currentRoot   string
}

func NewEngine(f FileFetcher, opts Options) *Engine {
	if opts.Concurrency <= 0 {
		opts.Concurrency = 8
	}
	if opts.KnownVars == nil {
		opts.KnownVars = map[string]string{}
	}
	if opts.DefaultBranches == nil {
		opts.DefaultBranches = map[string]string{}
	}
	return &Engine{
		Fetcher:  f,
		Opts:     opts,
		files:    map[string]*snapshot.File{},
		visiting: map[string]int{},
		resolved: map[string]struct{}{},
	}
}

// ResolveProject walks includes starting at the project's CI config.
func (e *Engine) ResolveProject(ctx context.Context, proj snapshot.Project) error {
	ref := proj.DefaultBranch
	if ref == "" {
		ref = "HEAD"
	}
	e.mu.Lock()
	e.Opts.DefaultBranches[proj.Path] = ref
	e.currentRoot = proj.Path
	if e.Opts.ProjectIDs == nil {
		e.Opts.ProjectIDs = map[string]int64{}
	}
	if proj.ID != 0 {
		e.Opts.ProjectIDs[proj.Path] = proj.ID
	}
	e.mu.Unlock()

	cfg := ParseCIConfigPath(proj.CIConfigPath)
	if cfg.IsCrossProject {
		otherRef := cfg.OtherRef
		if otherRef == "" {
			e.mu.Lock()
			db := e.Opts.DefaultBranches[cfg.OtherProject]
			e.mu.Unlock()
			if db != "" {
				otherRef = db
			} else {
				otherRef = "HEAD"
			}
		}
		rootKey := snapshot.FileKey(proj.Path, ref, ".gitlab-ci.yml")
		e.ensurePlaceholder(rootKey, proj.Path, ".gitlab-ci.yml", ref)
		toKey := snapshot.FileKey(cfg.OtherProject, otherRef, cfg.OtherPath)
		refKind := "branch"
		pinned, moving := false, true
		if cfg.OtherRef != "" {
			if k, _, err := e.Fetcher.RefKind(ctx, cfg.OtherProject, cfg.OtherRef); err == nil && k != "" {
				refKind = k
			} else if looksSHA(cfg.OtherRef) {
				refKind = "sha"
			} else if LooksLikeSemverTag(cfg.OtherRef) {
				refKind = "tag"
			}
			pinned = refKind == "tag" || refKind == "sha"
			moving = refKind == "branch"
		}
		e.addEdge(snapshot.Edge{
			FromKey: rootKey, ToKey: toKey, Kind: "project",
			FromProject: proj.Path, FromPath: ".gitlab-ci.yml", FromRef: ref,
			ToProject: cfg.OtherProject, ToPath: cfg.OtherPath, ToRef: otherRef,
			RefKind: refKind, Moving: moving, Pinned: pinned,
			Extra: map[string]string{"via": "ci_config_path"},
		})
		if err := e.resolveFile(ctx, cfg.OtherProject, cfg.OtherPath, otherRef, 0, rootKey, nil); err != nil {
			return err
		}
		e.markEdgeBrokenIfNeeded(rootKey, toKey)
		return nil
	}

	ciPath := cfg.LocalPath
	if ciPath == "" {
		ciPath = DefaultCIPath
	}
	return e.resolveFile(ctx, proj.Path, ciPath, ref, 0, "", nil)
}

func (e *Engine) ensurePlaceholder(key, project, filePath, ref string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, ok := e.files[key]; ok {
		return
	}
	e.files[key] = &snapshot.File{
		Key: key, ProjectPath: project, Path: filePath, Ref: ref,
	}
	e.fileCount++
}

func (e *Engine) resolveFile(ctx context.Context, project, filePath, ref string, depth int, fromKey string, inputs map[string]string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	filePath = NormalizeRepoPath(filePath)
	if filePath == "" {
		return nil
	}
	if depth > MaxIncludeDepth {
		e.warn(fmt.Sprintf("include depth exceeded (%d) at %s:%s", MaxIncludeDepth, project, filePath))
		return nil
	}
	key := snapshot.FileKey(project, ref, filePath)

	// Fetch/parse once; expand includes once per (file, effective inputs).
	sf, parsed, err := e.loadFile(ctx, project, filePath, ref, key, depth, fromKey)
	if err != nil {
		return err
	}
	if sf == nil {
		return nil
	}
	if parsed == nil {
		return nil
	}
	if parsed.InvalidConfig {
		return nil // file recorded; no edges
	}

	// Keep input values literal until $[[ … | expand_vars ]] (GitLab does not expand $VAR in inputs otherwise).
	fileInputs := mergeInputMaps(parsed.InputDefaults, inputs)
	pipelineProj, _ := e.pipelineContext(project, ref)
	rid := resolveIdentity(pipelineProj, key, fileInputs)

	e.mu.Lock()
	if e.fileCount >= MaxFilesPerScan && e.files[key] == nil {
		e.mu.Unlock()
		e.warn("file limit reached; stopping further include resolution")
		return nil
	}
	if d, loop := e.visiting[rid]; loop {
		e.mu.Unlock()
		e.warn(fmt.Sprintf("include cycle detected at %s (entered depth %d)", rid, d))
		return nil
	}
	if _, done := e.resolved[rid]; done {
		e.mu.Unlock()
		return nil
	}
	e.visiting[rid] = depth
	e.resolved[rid] = struct{}{}
	e.mu.Unlock()

	defer func() {
		e.mu.Lock()
		delete(e.visiting, rid)
		e.mu.Unlock()
	}()

	if e.Opts.OnProgress != nil {
		e.Opts.OnProgress(fmt.Sprintf("resolve %s", key))
	}

	for _, inc := range parsed.Includes {
		if err := e.handleInclude(ctx, project, filePath, ref, key, inc, depth, "", fileInputs); err != nil {
			return err
		}
	}
	for _, j := range parsed.Jobs {
		if j.Trigger == nil {
			continue
		}
		for _, inc := range j.Trigger.Include {
			if err := e.handleInclude(ctx, project, filePath, ref, key, inc, depth, j.Name, fileInputs); err != nil {
				return err
			}
		}
	}
	_ = fromKey
	_ = sf
	return nil
}

// loadFile fetches and parses once per file key. Re-includes with new inputs reuse the parse.
func (e *Engine) loadFile(ctx context.Context, project, filePath, ref, key string, depth int, fromKey string) (*snapshot.File, *ParsedCI, error) {
	e.mu.Lock()
	if sf, ok := e.files[key]; ok {
		parsed := e.parsedCache(key)
		e.mu.Unlock()
		return sf, parsed, nil
	}
	if e.fileCount >= MaxFilesPerScan {
		e.mu.Unlock()
		e.warn("file limit reached; stopping further include resolution")
		return nil, nil, nil
	}
	e.fileCount++
	e.mu.Unlock()

	content, sha, err := e.Fetcher.Fetch(ctx, project, filePath, ref)
	sf := &snapshot.File{
		Key: key, ProjectPath: project, Path: filePath, Ref: ref, SHA: sha,
	}
	if err != nil {
		switch {
		case IsExternal(err):
			sf.External = true
			sf.Error = err.Error()
		case IsForbidden(err):
			sf.Forbidden = true
			sf.Error = err.Error()
		case IsAbort(err) || IsNotScanned(err):
			sf.NotScanned = true
			sf.Error = "not scanned: " + err.Error()
			e.storeFile(key, sf, nil)
			return sf, nil, err
		case IsNotFound(err) && depth == 0 && (filePath == DefaultCIPath || fromKey == ""):
			sf.NoCI = true
			sf.Error = "no CI config"
		case IsNotFound(err):
			sf.Broken = true
			sf.Error = err.Error()
		default:
			if isRateLimitErr(err) {
				sf.NotScanned = true
				sf.Error = "not scanned: " + err.Error()
				e.storeFile(key, sf, nil)
				return sf, nil, err
			}
			sf.Broken = true
			sf.Error = err.Error()
		}
		e.storeFile(key, sf, nil)
		return sf, nil, nil
	}

	kind, _, _ := e.Fetcher.RefKind(ctx, project, ref)
	sf.RefKind = kind

	parsed, err := ParseCIYAML(content)
	if err != nil {
		sf.Broken = true
		sf.Error = err.Error()
		e.storeFile(key, sf, nil)
		return sf, nil, nil
	}
	if parsed.InvalidConfig {
		sf.InvalidConfig = true
		sf.Broken = true
		sf.Error = parsed.InvalidReason
		e.storeFile(key, sf, parsed)
		e.warn(fmt.Sprintf("%s: %s", key, parsed.InvalidReason))
		return sf, parsed, nil
	}

	sf.Stages = parsed.Stages
	sf.HasSpec = parsed.HasSpec
	sf.InputKeys = parsed.InputKeys
	for _, j := range parsed.Jobs {
		sf.Jobs = append(sf.Jobs, snapshot.Job{
			Name: j.Name, Hidden: j.Hidden, Stage: j.Stage,
			Extends: j.Extends, References: j.References, Trigger: j.Trigger != nil,
		})
	}
	e.storeFile(key, sf, parsed)
	return sf, parsed, nil
}

func (e *Engine) storeFile(key string, sf *snapshot.File, parsed *ParsedCI) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.files[key] = sf
	if e.parseByKey == nil {
		e.parseByKey = map[string]*ParsedCI{}
	}
	if parsed != nil {
		e.parseByKey[key] = parsed
	}
}

func (e *Engine) parsedCache(key string) *ParsedCI {
	if e.parseByKey == nil {
		return nil
	}
	return e.parseByKey[key]
}

func mergeInputMaps(defaults, override map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range defaults {
		out[k] = v
	}
	for k, v := range override {
		out[k] = v
	}
	return out
}

// resolveIdentity keys expansion by pipeline project + file + effective inputs.
// Same template inputs like $LEAF_NAME expand differently per consumer CI variables.
func resolveIdentity(pipelineProject, fileKey string, inputs map[string]string) string {
	var b strings.Builder
	b.WriteString(pipelineProject)
	b.WriteByte(0)
	b.WriteString(fileKey)
	if len(inputs) == 0 {
		return b.String()
	}
	keys := make([]string, 0, len(inputs))
	for k := range inputs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		b.WriteByte(0)
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(inputs[k])
	}
	return b.String()
}

// pipelineContext is the including/consumer project for expand_vars (GitLab semantics).
func (e *Engine) pipelineContext(fileProject, fileRef string) (project, ref string) {
	e.mu.Lock()
	root := e.currentRoot
	db := ""
	if root != "" {
		db = e.Opts.DefaultBranches[root]
	}
	e.mu.Unlock()
	if root == "" {
		return fileProject, fileRef
	}
	if db == "" {
		db = fileRef
	}
	return root, db
}

func (e *Engine) handleInclude(ctx context.Context, curProject, curPath, curRef, fromKey string, inc Include, depth int, consumerJob string, fileInputs map[string]string) error {
	edgeKind := inc.Kind
	if consumerJob != "" && edgeKind != "" {
		edgeKind = "trigger"
	}
	switch inc.Kind {
	case "local":
		return e.includeLocal(ctx, curProject, curPath, curRef, fromKey, inc, depth, consumerJob, edgeKind, fileInputs)
	case "project":
		return e.includeProject(ctx, curProject, curPath, curRef, fromKey, inc, depth, consumerJob, edgeKind, fileInputs)
	case "template":
		return e.includeTemplate(ctx, curProject, curPath, curRef, fromKey, inc, depth, consumerJob, edgeKind, fileInputs)
	case "component":
		return e.recordComponent(fromKey, curProject, curPath, curRef, inc, depth, consumerJob, edgeKind, fileInputs)
	case "remote":
		return e.recordRemote(fromKey, curProject, curPath, curRef, inc, depth, consumerJob, edgeKind, fileInputs)
	default:
		e.warn(fmt.Sprintf("unknown include kind from %s: %+v", fromKey, inc))
		return nil
	}
}

func (e *Engine) includeLocal(ctx context.Context, project, curPath, ref, fromKey string, inc Include, depth int, consumerJob, edgeKind string, fileInputs map[string]string) error {
	expanded, unresolved := e.expandPath(ctx, project, ref, inc.Local, fileInputs)
	var targets []string
	if strings.ContainsAny(expanded, "*?[") && !containsUnresolved(expanded) {
		files, err := e.Fetcher.ListGlob(ctx, project, ref, NormalizeRepoPath(expanded))
		if err != nil {
			e.addEdge(brokenEdge(fromKey, project, curPath, ref, edgeKind, expanded, err.Error(), depth, consumerJob, unresolved))
			return nil
		}
		if len(files) == 0 {
			e.addEdge(snapshot.Edge{
				FromKey: fromKey, Kind: edgeKind, FromProject: project, FromPath: curPath, FromRef: ref,
				ToPath: expanded, Broken: true, Error: ErrEmptyGlob(expanded).Error(),
				Depth: depth, ConsumerJob: consumerJob, Conditional: inc.Rules, Unresolved: unresolved,
				Extra: map[string]string{"empty_glob": "1"},
			})
			return nil
		}
		targets = files
	} else if !containsUnresolved(expanded) {
		p := expanded
		if strings.HasPrefix(p, "./") || strings.HasPrefix(p, "../") {
			base := path.Dir(curPath)
			p = path.Clean(path.Join(base, p))
		}
		p = NormalizeRepoPath(p)
		if p == "" {
			return nil
		}
		targets = []string{p}
	} else {
		e.addEdge(snapshot.Edge{
			FromKey: fromKey, Kind: edgeKind, FromProject: project, FromPath: curPath, FromRef: ref,
			ToPath: expanded, Unresolved: unresolved, Depth: depth, ConsumerJob: consumerJob,
			Conditional: inc.Rules, InputKeys: inputKeys(inc),
		})
		return nil
	}

	for _, t := range targets {
		t = NormalizeRepoPath(t)
		toKey := snapshot.FileKey(project, ref, t)
		e.addEdge(snapshot.Edge{
			FromKey: fromKey, ToKey: toKey, Kind: edgeKind,
			FromProject: project, FromPath: curPath, FromRef: ref,
			ToProject: project, ToPath: t, ToRef: ref, RefKind: "n/a",
			Depth: depth, ConsumerJob: consumerJob, Conditional: inc.Rules,
			Unresolved: unresolved, InputKeys: inputKeys(inc),
		})
		if err := e.resolveFile(ctx, project, t, ref, depth+1, fromKey, inc.Inputs); err != nil {
			return err
		}
		e.markEdgeBrokenIfNeeded(fromKey, toKey)
	}
	return nil
}

func (e *Engine) includeProject(ctx context.Context, curProject, curPath, curRef, fromKey string, inc Include, depth int, consumerJob, edgeKind string, fileInputs map[string]string) error {
	proj, u1 := e.expandPath(ctx, curProject, curRef, inc.Project, fileInputs)
	ref := inc.Ref
	var u2 []string
	if ref != "" {
		ref, u2 = e.expandPath(ctx, curProject, curRef, ref, fileInputs)
	}
	unresolved := append(u1, u2...)
	files := inc.File
	if len(files) == 0 {
		files = []string{DefaultCIPath}
	}

	pinned, moving := false, false
	refKind := "unresolved"
	if ref == "" {
		moving = true
		refKind = "branch"
		e.mu.Lock()
		db := e.Opts.DefaultBranches[proj]
		e.mu.Unlock()
		if db != "" {
			ref = db
		} else {
			ref = "HEAD"
		}
	} else if containsUnresolved(ref) || containsUnresolved(proj) {
		refKind = "unresolved"
	} else {
		k, _, err := e.Fetcher.RefKind(ctx, proj, ref)
		if err == nil && k != "" {
			refKind = k
		}
		switch refKind {
		case "tag", "sha":
			pinned = true
		case "branch":
			moving = true
		default:
			if looksSHA(ref) {
				pinned, refKind = true, "sha"
			} else if LooksLikeSemverTag(ref) {
				pinned, refKind = true, "tag"
			} else {
				moving, refKind = true, "branch"
			}
		}
	}

	for _, f := range files {
		fp, uf := e.expandPath(ctx, curProject, curRef, f, fileInputs)
		fp = NormalizeRepoPath(fp)
		unres := append(unresolved, uf...)
		if containsUnresolved(proj) || containsUnresolved(fp) || containsUnresolved(ref) {
			e.addEdge(snapshot.Edge{
				FromKey: fromKey, Kind: edgeKind, FromProject: curProject, FromPath: curPath, FromRef: curRef,
				ToProject: proj, ToPath: fp, ToRef: ref, RefKind: refKind,
				Pinned: pinned, Moving: moving, Unresolved: unres, Depth: depth,
				ConsumerJob: consumerJob, Conditional: inc.Rules, InputKeys: inputKeys(inc),
			})
			continue
		}
		toKey := snapshot.FileKey(proj, ref, fp)
		e.addEdge(snapshot.Edge{
			FromKey: fromKey, ToKey: toKey, Kind: edgeKind,
			FromProject: curProject, FromPath: curPath, FromRef: curRef,
			ToProject: proj, ToPath: fp, ToRef: ref, RefKind: refKind,
			Pinned: pinned, Moving: moving, Depth: depth,
			ConsumerJob: consumerJob, Conditional: inc.Rules, InputKeys: inputKeys(inc),
			Unresolved: unres,
		})
		if err := e.resolveFile(ctx, proj, fp, ref, depth+1, fromKey, inc.Inputs); err != nil {
			return err
		}
		e.markEdgeBrokenIfNeeded(fromKey, toKey)
	}
	return nil
}

func (e *Engine) includeTemplate(ctx context.Context, curProject, curPath, curRef, fromKey string, inc Include, depth int, consumerJob, edgeKind string, fileInputs map[string]string) error {
	tmpl, unresolved := e.expandPath(ctx, curProject, curRef, inc.Template, fileInputs)
	project := "gitlab-org/gitlab"
	filePath := NormalizeRepoPath("lib/gitlab/ci/templates/" + strings.TrimPrefix(tmpl, "/"))
	ref := "master"
	toKey := snapshot.FileKey(project, ref, filePath)
	edge := snapshot.Edge{
		FromKey: fromKey, ToKey: toKey, Kind: edgeKind,
		FromProject: curProject, FromPath: curPath, FromRef: curRef,
		ToProject: project, ToPath: filePath, ToRef: ref,
		// Built-in templates are neither pinned nor moving for audit/report counts.
		RefKind: "template", Moving: false, Pinned: false, Depth: depth, ConsumerJob: consumerJob,
		Conditional: inc.Rules, Unresolved: unresolved,
		Extra: map[string]string{"template": tmpl, "gitlab_template": "1"},
	}
	if e.Opts.RecordTemplatesOnly {
		edge.Extra["recorded"] = "offline"
		e.addEdge(edge)
		e.mu.Lock()
		if _, ok := e.files[toKey]; !ok {
			e.files[toKey] = &snapshot.File{
				Key: toKey, ProjectPath: project, Path: filePath, Ref: ref,
				External: true, Error: "template recorded offline (not fetched)",
			}
			e.fileCount++
		}
		e.mu.Unlock()
		return nil
	}
	e.addEdge(edge)
	if err := e.resolveFile(ctx, project, filePath, ref, depth+1, fromKey, inc.Inputs); err != nil {
		return err
	}
	// Self-managed instances usually lack gitlab-org/gitlab; built-in templates still
	// resolve inside GitLab. Demote a failed fetch to External so audit does not HIGH.
	e.mu.Lock()
	if f := e.files[toKey]; f != nil && (f.Broken || f.Forbidden) {
		f.Broken = false
		f.Forbidden = false
		f.External = true
		f.Error = "GitLab built-in template (not fetched from this instance)"
	}
	e.mu.Unlock()
	return nil
}

func (e *Engine) recordComponent(fromKey, curProject, curPath, curRef string, inc Include, depth int, consumerJob, edgeKind string, fileInputs map[string]string) error {
	comp, unresolved := e.expandPath(context.Background(), curProject, curRef, inc.Component, fileInputs)
	e.addEdge(snapshot.Edge{
		FromKey: fromKey, Kind: edgeKind, FromProject: curProject, FromPath: curPath, FromRef: curRef,
		Component: comp, Depth: depth, ConsumerJob: consumerJob, Conditional: inc.Rules,
		Unresolved: unresolved, InputKeys: inputKeys(inc),
		RefKind: componentRefKind(comp), Pinned: componentPinned(comp), Moving: !componentPinned(comp),
	})
	return nil
}

func (e *Engine) recordRemote(fromKey, curProject, curPath, curRef string, inc Include, depth int, consumerJob, edgeKind string, fileInputs map[string]string) error {
	remote, unresolved := e.expandPath(context.Background(), curProject, curRef, inc.Remote, fileInputs)
	edge := snapshot.Edge{
		FromKey: fromKey, Kind: edgeKind, FromProject: curProject, FromPath: curPath, FromRef: curRef,
		RemoteURL: remote, Depth: depth, ConsumerJob: consumerJob, Conditional: inc.Rules,
		Unresolved: unresolved, RefKind: "n/a",
	}
	if e.Opts.FetchRemotes && remote != "" && !containsUnresolved(remote) {
		edge.Extra = map[string]string{"fetch": "requested"}
	}
	e.addEdge(edge)
	return nil
}

func (e *Engine) addEdge(edge snapshot.Edge) {
	id := atomic.AddInt64(&e.edgeSeq, 1)
	edge.ID = fmt.Sprintf("e%d", id)
	if edge.Kind == "" {
		edge.Kind = "project"
	}
	if edge.ToPath != "" {
		edge.ToPath = NormalizeRepoPath(edge.ToPath)
	}
	if edge.FromPath != "" {
		edge.FromPath = NormalizeRepoPath(edge.FromPath)
	}
	e.mu.Lock()
	e.edges = append(e.edges, edge)
	root := e.currentRoot
	if root == "" {
		root = edge.FromProject
	}
	if e.includeCounts == nil {
		e.includeCounts = map[string]int{}
	}
	e.includeCounts[root]++
	if e.includeCounts[root] == MaxNestedIncludes+1 {
		e.warnings = append(e.warnings, fmt.Sprintf(
			"%s: exceeded GitLab's limit of %d nested includes (ciroots continues; GitLab lint would reject)",
			root, MaxNestedIncludes))
	}
	e.mu.Unlock()
}

// markEdgeBrokenIfNeeded attributes a missing/unreadable include to the consumer edge.
func (e *Engine) markEdgeBrokenIfNeeded(fromKey, toKey string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	f := e.files[toKey]
	if f == nil || f.NoCI || f.NotScanned || f.External || f.Forbidden {
		return
	}
	if !f.Broken {
		return
	}
	for i := range e.edges {
		if e.edges[i].FromKey == fromKey && e.edges[i].ToKey == toKey {
			e.edges[i].Broken = true
			if e.edges[i].Error == "" {
				e.edges[i].Error = f.Error
			}
		}
	}
}

// RegisterOrphanTemplate records a YAML path found by walking a template repo tree
// that was not reached via includes (so unused-template-file can fire).
func (e *Engine) RegisterOrphanTemplate(project, filePath, ref string) {
	filePath = NormalizeRepoPath(filePath)
	if filePath == "" {
		return
	}
	if ref == "" {
		ref = "HEAD"
	}
	key := snapshot.FileKey(project, ref, filePath)
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, ok := e.files[key]; ok {
		return
	}
	e.files[key] = &snapshot.File{
		Key: key, ProjectPath: project, Path: filePath, Ref: ref,
	}
	e.fileCount++
}

// expandPath expands $[[ inputs.x | fn… ]] and predefined/$VAR using KnownVars + project context,
// optionally resolving referenced project/group CI variables via ResolveVar.
// expand_vars looks up variables on the pipeline/consumer project (currentRoot), matching GitLab.
func (e *Engine) expandPath(ctx context.Context, project, ref, s string, inputs map[string]string) (string, []string) {
	pathKnown := e.projectKnown(project, ref)
	varsProj, varsRef := e.pipelineContext(project, ref)
	varsKnown := e.projectKnown(varsProj, varsRef)
	expanded, unresolved, unknown := ExpandPathFull(s, pathKnown, varsKnown, inputs)
	for _, fn := range unknown {
		e.warn(fmt.Sprintf("unknown input interpolation function %q in %s", fn, s))
	}
	if e.Opts.ResolveVar == nil || len(unresolved) == 0 {
		return expanded, unresolved
	}
	fetched := false
	for _, name := range unresolved {
		if strings.HasPrefix(name, "inputs.") {
			continue
		}
		if _, ok := varsKnown[name]; ok {
			continue
		}
		if _, ok := pathKnown[name]; ok {
			continue
		}
		// Prefer the including/consumer project (expand_vars / pipeline CI vars).
		if v, ok := e.Opts.ResolveVar(ctx, varsProj, name); ok {
			varsKnown[name] = v
			pathKnown[name] = v
			fetched = true
			continue
		}
		if varsProj != project {
			if v, ok := e.Opts.ResolveVar(ctx, project, name); ok {
				pathKnown[name] = v
				fetched = true
			}
		}
	}
	if !fetched {
		return expanded, unresolved
	}
	expanded, unresolved, unknown = ExpandPathFull(s, pathKnown, varsKnown, inputs)
	for _, fn := range unknown {
		e.warn(fmt.Sprintf("unknown input interpolation function %q in %s", fn, s))
	}
	return expanded, unresolved
}

func (e *Engine) projectKnown(project, ref string) map[string]string {
	out := map[string]string{}
	for k, v := range e.Opts.KnownVars {
		out[k] = v
	}
	baseURL := strings.TrimRight(e.Opts.BaseURL, "/")
	if baseURL != "" {
		out["CI_SERVER_URL"] = baseURL
		host := strings.TrimPrefix(baseURL, "https://")
		host = strings.TrimPrefix(host, "http://")
		proto := "https"
		if strings.HasPrefix(baseURL, "http://") {
			proto = "http"
		}
		out["CI_SERVER_HOST"] = host
		out["CI_SERVER_FQDN"] = host
		out["CI_SERVER_PROTOCOL"] = proto
		out["CI_API_V4_URL"] = baseURL + "/api/v4"
	}
	if project != "" {
		out["CI_PROJECT_PATH"] = project
		parts := strings.Split(project, "/")
		out["CI_PROJECT_NAME"] = parts[len(parts)-1]
		if len(parts) > 1 {
			out["CI_PROJECT_NAMESPACE"] = strings.Join(parts[:len(parts)-1], "/")
			out["CI_PROJECT_ROOT_NAMESPACE"] = parts[0]
		} else {
			out["CI_PROJECT_NAMESPACE"] = project
			out["CI_PROJECT_ROOT_NAMESPACE"] = project
		}
		out["CI_PROJECT_PATH_SLUG"] = slugify(project)
		if id, ok := e.Opts.ProjectIDs[project]; ok && id != 0 {
			out["CI_PROJECT_ID"] = fmt.Sprintf("%d", id)
		}
	}
	e.mu.Lock()
	db := e.Opts.DefaultBranches[project]
	e.mu.Unlock()
	if db != "" {
		out["CI_DEFAULT_BRANCH"] = db
	}
	if ref != "" && ref != "HEAD" {
		out["CI_COMMIT_REF_NAME"] = ref
		out["CI_COMMIT_BRANCH"] = ref
	} else if db != "" {
		out["CI_COMMIT_REF_NAME"] = db
		out["CI_COMMIT_BRANCH"] = db
	}
	return out
}

func slugify(s string) string {
	s = strings.ToLower(s)
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	return b.String()
}

func (e *Engine) warn(msg string) {
	e.mu.Lock()
	e.warnings = append(e.warnings, msg)
	e.mu.Unlock()
}

// Warn appends a scan warning (exported for template discovery).
func (e *Engine) Warn(msg string) { e.warn(msg) }

func (e *Engine) Snapshot(projects []snapshot.Project, source, baseURL, group string) *snapshot.Snapshot {
	e.mu.Lock()
	defer e.mu.Unlock()
	files := make([]snapshot.File, 0, len(e.files))
	for _, f := range e.files {
		files = append(files, *f)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Key < files[j].Key })
	edges := make([]snapshot.Edge, 0, len(e.edges))
	edges = append(edges, e.edges...)
	s := &snapshot.Snapshot{
		Version: snapshot.SchemaVersion,
		Meta: snapshot.Meta{
			Source: source, BaseURL: baseURL, GroupPath: group, ToolVersion: version.Version,
		},
		Projects: projects, Files: files, Edges: edges,
		Warnings: append([]string(nil), e.warnings...),
	}
	s.Finalize()
	return s
}

func brokenEdge(fromKey, project, path, ref, kind, local, err string, depth int, job string, unresolved []string) snapshot.Edge {
	return snapshot.Edge{
		FromKey: fromKey, Kind: kind, FromProject: project, FromPath: path, FromRef: ref,
		ToPath: local, Broken: true, Error: err, Depth: depth, ConsumerJob: job, Unresolved: unresolved,
	}
}

func inputKeys(inc Include) []string {
	if len(inc.Inputs) == 0 {
		return nil
	}
	keys := make([]string, 0, len(inc.Inputs))
	for k := range inc.Inputs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func containsUnresolved(s string) bool { return strings.Contains(s, "$") }

func looksSHA(s string) bool {
	if len(s) < 7 || len(s) > 40 {
		return false
	}
	for _, c := range s {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func componentRefKind(comp string) string {
	_, ver, ok := strings.Cut(comp, "@")
	if !ok || ver == "" {
		return "unresolved"
	}
	if strings.HasPrefix(ver, "~") {
		return "branch"
	}
	if looksSHA(ver) {
		return "sha"
	}
	if LooksLikeSemverTag(ver) || strings.HasPrefix(ver, "v") {
		return "tag"
	}
	return "branch"
}

func componentPinned(comp string) bool {
	k := componentRefKind(comp)
	return k == "tag" || k == "sha"
}

// GlobMatch filters paths by doublestar pattern.
func GlobMatch(pattern string, paths []string) []string {
	var out []string
	pattern = NormalizeRepoPath(pattern)
	for _, p := range paths {
		ok, err := doublestar.Match(pattern, NormalizeRepoPath(p))
		if err == nil && ok {
			out = append(out, NormalizeRepoPath(p))
		}
	}
	return out
}

func isRateLimitErr(err error) bool {
	if err == nil {
		return false
	}
	s := err.Error()
	return strings.Contains(s, "rate limited") || strings.Contains(s, "Rate limited") || strings.Contains(s, "Retry-After")
}

// MarkProjectNotScanned records a placeholder when a project was never resolved.
func (e *Engine) MarkProjectNotScanned(proj snapshot.Project, reason string) {
	ref := proj.DefaultBranch
	if ref == "" {
		ref = "HEAD"
	}
	cfg := ParseCIConfigPath(proj.CIConfigPath)
	ciPath := cfg.LocalPath
	if cfg.IsCrossProject {
		ciPath = ".gitlab-ci.yml"
	}
	if ciPath == "" {
		ciPath = DefaultCIPath
	}
	key := snapshot.FileKey(proj.Path, ref, ciPath)
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, ok := e.files[key]; ok {
		return
	}
	e.fileCount++
	e.files[key] = &snapshot.File{
		Key: key, ProjectPath: proj.Path, Path: ciPath, Ref: ref,
		NotScanned: true, Error: "not scanned: " + reason,
	}
}
