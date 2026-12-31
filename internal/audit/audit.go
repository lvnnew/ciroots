package audit

import (
	"fmt"
	"sort"
	"strings"

	"github.com/lvnnew/ciroots/internal/resolve"
	"github.com/lvnnew/ciroots/internal/snapshot"
)

type Severity string

const (
	SeverityCritical Severity = "critical"
	SeverityHigh     Severity = "high"
	SeverityMedium   Severity = "medium"
	SeverityLow      Severity = "low"
	SeverityInfo     Severity = "info"
)

var severityOrder = map[Severity]int{
	SeverityCritical: 5,
	SeverityHigh:     4,
	SeverityMedium:   3,
	SeverityLow:      2,
	SeverityInfo:     1,
}

type Finding struct {
	ID       string   `json:"id"`
	Rule     string   `json:"rule"`
	Severity Severity `json:"severity"`
	Project  string   `json:"project,omitempty"`
	File     string   `json:"file,omitempty"`
	Ref      string   `json:"ref,omitempty"`
	Message  string   `json:"message"`
	Evidence string   `json:"evidence,omitempty"`
}

type Report struct {
	Findings []Finding      `json:"findings"`
	Counts   map[string]int `json:"counts"`
}

func Run(snap *snapshot.Snapshot) *Report {
	var findings []Finding
	findings = append(findings, unpinnedIncludes(snap)...)
	findings = append(findings, brokenIncludes(snap)...)
	findings = append(findings, accessDenied(snap)...)
	findings = append(findings, noCIProjects(snap)...)
	findings = append(findings, unusedTemplateFiles(snap)...)
	findings = append(findings, unusedHiddenJobs(snap)...)
	findings = append(findings, versionSpread(snap)...)
	findings = append(findings, outdatedHints(snap)...)
	findings = append(findings, includeLimitExceeded(snap)...)
	findings = append(findings, invalidConfig(snap)...)

	sort.Slice(findings, func(i, j int) bool {
		if severityOrder[findings[i].Severity] != severityOrder[findings[j].Severity] {
			return severityOrder[findings[i].Severity] > severityOrder[findings[j].Severity]
		}
		return findings[i].ID < findings[j].ID
	})

	counts := map[string]int{}
	for _, f := range findings {
		counts[string(f.Severity)]++
		counts["total"]++
	}
	return &Report{Findings: findings, Counts: counts}
}

func unpinnedIncludes(snap *snapshot.Snapshot) []Finding {
	type groupKey struct {
		project, path, ref string
	}
	type group struct {
		count     int
		consumers []string
		refKind   string
		sample    snapshot.Edge
	}
	groups := map[groupKey]*group{}
	for _, e := range snap.Edges {
		if e.Kind == "template" || (e.Extra != nil && e.Extra["gitlab_template"] == "1") {
			continue
		}
		if e.Kind != "project" && e.Kind != "component" && e.Kind != "trigger" {
			continue
		}
		if !e.Moving || e.Pinned {
			continue
		}
		if e.ToProject == "" && e.Component == "" {
			continue
		}
		k := groupKey{e.ToProject, e.ToPath, e.ToRef}
		if e.Component != "" {
			name, version, _ := strings.Cut(e.Component, "@")
			k = groupKey{name, "", version}
		}
		g := groups[k]
		if g == nil {
			g = &group{refKind: e.RefKind, sample: e}
			groups[k] = g
		}
		g.count++
		g.consumers = appendUnique(g.consumers, e.FromProject)
	}
	var out []Finding
	n := 0
	keys := make([]groupKey, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if groups[keys[i]].count != groups[keys[j]].count {
			return groups[keys[i]].count > groups[keys[j]].count
		}
		if a, b := keys[i].project+keys[i].path, keys[j].project+keys[j].path; a != b {
			return a < b
		}
		return keys[i].ref < keys[j].ref
	})
	for _, k := range keys {
		g := groups[k]
		n++
		target := includeLabel(g.sample)
		base := target
		switch {
		case g.sample.Component != "":
			target = k.project
			base = k.project[strings.LastIndex(k.project, "/")+1:]
		case k.path != "":
			base = k.path[strings.LastIndex(k.path, "/")+1:]
		}
		ref := k.ref
		if ref == "" {
			ref = "(default)"
		}
		msg := fmt.Sprintf("%d consumers use %s on %s", g.count, base, ref)
		if g.count == 1 {
			msg = fmt.Sprintf("1 consumer uses %s on %s", base, ref)
		}
		out = append(out, Finding{
			ID:       fmt.Sprintf("unpinned-%d", n),
			Rule:     "unpinned-include",
			Severity: SeverityMedium,
			Project:  k.project,
			File:     k.path,
			Ref:      k.ref,
			Message:  msg,
			Evidence: fmt.Sprintf("%s @ %s (%s); e.g. %s", target, ref, g.refKind, strings.Join(g.consumers[:min(3, len(g.consumers))], ", ")),
		})
	}
	return out
}

func brokenIncludes(snap *snapshot.Snapshot) []Finding {
	notScanned := map[string]bool{}
	for _, f := range snap.Files {
		if f.NotScanned {
			notScanned[f.Key] = true
		}
	}
	var out []Finding
	n := 0
	for _, e := range snap.Edges {
		if !e.Broken {
			continue
		}
		if notScanned[e.ToKey] {
			continue
		}
		n++
		target := includeLabel(e)
		rule := "broken-include"
		msg := fmt.Sprintf("include of %s could not be resolved", target)
		if e.Extra != nil && e.Extra["empty_glob"] == "1" {
			rule = "empty-glob"
			msg = fmt.Sprintf("local glob %s matched no files", e.ToPath)
		}
		out = append(out, Finding{
			ID:       fmt.Sprintf("broken-edge-%d", n),
			Rule:     rule,
			Severity: SeverityHigh,
			Project:  e.FromProject,
			File:     e.FromPath,
			Ref:      e.ToRef,
			Message:  msg,
			Evidence: e.Error,
		})
	}
	idx := snap.Index()
	for _, f := range snap.Files {
		if f.NoCI || f.Forbidden || f.External || f.NotScanned || f.InvalidConfig {
			continue
		}
		if !f.Broken {
			continue
		}
		// Prefer consumer-edge attribution when an inbound include exists.
		if len(idx.InEdges[f.Key]) > 0 {
			continue
		}
		n++
		out = append(out, Finding{
			ID:       fmt.Sprintf("broken-file-%d", n),
			Rule:     "broken-include",
			Severity: SeverityHigh,
			Project:  f.ProjectPath,
			File:     f.Path,
			Ref:      f.Ref,
			Message:  fmt.Sprintf("CI file %s is missing or unreadable", f.Path),
			Evidence: f.Error,
		})
	}
	return out
}

func invalidConfig(snap *snapshot.Snapshot) []Finding {
	var out []Finding
	n := 0
	for _, f := range snap.Files {
		if !f.InvalidConfig {
			continue
		}
		n++
		out = append(out, Finding{
			ID:       fmt.Sprintf("invalid-config-%d", n),
			Rule:     "invalid-config",
			Severity: SeverityHigh,
			Project:  f.ProjectPath,
			File:     f.Path,
			Ref:      f.Ref,
			Message:  f.Error,
			Evidence: "GitLab rejects CI configs with more than two YAML documents",
		})
	}
	return out
}

func includeLimitExceeded(snap *snapshot.Snapshot) []Finding {
	idx := snap.Index()
	var out []Finding
	n := 0
	for _, p := range snap.Projects {
		ci := p.CIConfigPath
		if ci == "" {
			ci = ".gitlab-ci.yml"
		}
		roots := []string{
			snapshot.FileKey(p.Path, p.DefaultBranch, ci),
			snapshot.FileKey(p.Path, "HEAD", ci),
		}
		seenRoot := map[string]struct{}{}
		count := 0
		for _, root := range roots {
			if _, ok := seenRoot[root]; ok {
				continue
			}
			seenRoot[root] = struct{}{}
			if _, ok := idx.ByKey[root]; !ok && p.DefaultBranch != "" && !strings.HasSuffix(root, "@HEAD:"+ci) {
				continue
			}
			c := countReachableIncludes(idx, root)
			if c > count {
				count = c
			}
		}
		if count <= resolveMaxNestedIncludes() {
			continue
		}
		n++
		out = append(out, Finding{
			ID:       fmt.Sprintf("include-limit-%d", n),
			Rule:     "include-limit",
			Severity: SeverityMedium,
			Project:  p.Path,
			File:     ci,
			Message:  fmt.Sprintf("expanded include graph has %d includes (GitLab rejects >150 nested includes)", count),
		})
	}
	return out
}

func resolveMaxNestedIncludes() int { return resolve.MaxNestedIncludes }

func countReachableIncludes(idx *snapshot.Index, root string) int {
	if idx == nil || root == "" {
		return 0
	}
	seen := map[string]struct{}{}
	var stack []string
	stack = append(stack, root)
	visitedFiles := map[string]struct{}{root: {}}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, e := range idx.OutEdges[cur] {
			ek := e.ID
			if ek == "" {
				ek = e.FromKey + "->" + e.ToKey + "|" + e.ToPath
			}
			if _, ok := seen[ek]; ok {
				continue
			}
			seen[ek] = struct{}{}
			if e.ToKey != "" {
				if _, ok := visitedFiles[e.ToKey]; !ok {
					visitedFiles[e.ToKey] = struct{}{}
					stack = append(stack, e.ToKey)
				}
			}
		}
	}
	return len(seen)
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func accessDenied(snap *snapshot.Snapshot) []Finding {
	var out []Finding
	n := 0
	for _, f := range snap.Files {
		if !f.Forbidden {
			continue
		}
		n++
		out = append(out, Finding{
			ID:       fmt.Sprintf("forbidden-%d", n),
			Rule:     "no-access",
			Severity: SeverityMedium,
			Project:  f.ProjectPath,
			File:     f.Path,
			Ref:      f.Ref,
			Message:  fmt.Sprintf("no access to %s (HTTP 403) — distinct from a broken include", f.Path),
			Evidence: f.Error,
		})
	}
	return out
}

func noCIProjects(snap *snapshot.Snapshot) []Finding {
	var out []Finding
	n := 0
	for _, f := range snap.Files {
		if !f.NoCI {
			continue
		}
		n++
		out = append(out, Finding{
			ID:       fmt.Sprintf("no-ci-%d", n),
			Rule:     "no-ci",
			Severity: SeverityInfo,
			Project:  f.ProjectPath,
			File:     f.Path,
			Ref:      f.Ref,
			Message:  "project has no CI config (not a broken include)",
			Evidence: f.Error,
		})
	}
	return out
}

func unusedTemplateFiles(snap *snapshot.Snapshot) []Finding {
	idx := snap.Index()
	roots := map[string]struct{}{}
	for _, p := range snap.Projects {
		ci := p.CIConfigPath
		if ci == "" {
			ci = ".gitlab-ci.yml"
		}
		roots[snapshot.FileKey(p.Path, p.DefaultBranch, ci)] = struct{}{}
		roots[snapshot.FileKey(p.Path, "HEAD", ci)] = struct{}{}
	}
	var out []Finding
	n := 0
	for _, f := range snap.Files {
		if f.NoCI || f.Forbidden || f.External || f.Broken || f.NotScanned {
			continue
		}
		if _, isRoot := roots[f.Key]; isRoot {
			continue
		}
		if !looksLikeTemplate(f.Path) {
			continue
		}
		if len(idx.InEdges[f.Key]) > 0 {
			continue
		}
		n++
		out = append(out, Finding{
			ID:       fmt.Sprintf("unused-file-%d", n),
			Rule:     "unused-template-file",
			Severity: SeverityLow,
			Project:  f.ProjectPath,
			File:     f.Path,
			Ref:      f.Ref,
			Message:  fmt.Sprintf("template file %s has no consumers in this snapshot", f.Path),
		})
	}
	return out
}

func unusedHiddenJobs(snap *snapshot.Snapshot) []Finding {
	used := map[string]struct{}{}
	defined := map[string][]string{}

	for _, f := range snap.Files {
		for _, j := range f.Jobs {
			for _, e := range j.Extends {
				used[f.ProjectPath+"|"+e] = struct{}{}
				used[e] = struct{}{}
			}
			for _, r := range j.References {
				job := r
				if i := strings.Index(r, "/"); i >= 0 {
					job = r[:i]
				}
				used[f.ProjectPath+"|"+job] = struct{}{}
				used[job] = struct{}{}
			}
			if j.Hidden {
				defined[f.Key] = append(defined[f.Key], j.Name)
			}
		}
	}

	var out []Finding
	n := 0
	for fileKey, jobs := range defined {
		f := snap.Index().ByKey[fileKey]
		if f == nil {
			continue
		}
		for _, job := range jobs {
			if _, ok := used[job]; ok {
				continue
			}
			if _, ok := used[f.ProjectPath+"|"+job]; ok {
				continue
			}
			n++
			out = append(out, Finding{
				ID:       fmt.Sprintf("unused-job-%d", n),
				Rule:     "unused-hidden-job",
				Severity: SeverityInfo,
				Project:  f.ProjectPath,
				File:     f.Path,
				Message:  fmt.Sprintf("hidden job %q in %s is never extended or referenced in this snapshot", job, f.Path),
			})
		}
	}
	return out
}

func versionSpread(snap *snapshot.Snapshot) []Finding {
	type key struct{ project, path string }
	refs := map[key]map[string]int{}
	for _, e := range snap.Edges {
		if e.ToProject == "" || e.ToPath == "" {
			continue
		}
		if e.Kind != "project" && e.Kind != "trigger" {
			continue
		}
		k := key{e.ToProject, e.ToPath}
		if refs[k] == nil {
			refs[k] = map[string]int{}
		}
		ref := e.ToRef
		if ref == "" {
			ref = "(default)"
		}
		refs[k][ref]++
	}
	var out []Finding
	n := 0
	for k, set := range refs {
		if len(set) < 2 {
			continue
		}
		n++
		parts := make([]string, 0, len(set))
		for r, c := range set {
			parts = append(parts, fmt.Sprintf("%s×%d", r, c))
		}
		sort.Strings(parts)
		out = append(out, Finding{
			ID:       fmt.Sprintf("spread-%d", n),
			Rule:     "version-spread",
			Severity: SeverityMedium,
			Project:  k.project,
			File:     k.path,
			Message:  fmt.Sprintf("%s is included at multiple refs", k.project+":"+k.path),
			Evidence: strings.Join(parts, ", "),
		})
	}
	return out
}

func outdatedHints(snap *snapshot.Snapshot) []Finding {
	type key struct{ project, path string }
	tags := map[key][]string{}
	for _, e := range snap.Edges {
		if e.RefKind != "tag" || e.ToRef == "" {
			continue
		}
		k := key{e.ToProject, e.ToPath}
		tags[k] = appendUnique(tags[k], e.ToRef)
	}
	var out []Finding
	n := 0
	for k, list := range tags {
		if len(list) < 2 {
			continue
		}
		sort.Strings(list)
		n++
		out = append(out, Finding{
			ID:       fmt.Sprintf("outdated-%d", n),
			Rule:     "outdated-ref",
			Severity: SeverityLow,
			Project:  k.project,
			File:     k.path,
			Message:  fmt.Sprintf("%s has multiple tag versions in use; some consumers may be behind", k.project+":"+k.path),
			Evidence: strings.Join(list, ", "),
		})
	}
	return out
}

func includeLabel(e snapshot.Edge) string {
	if e.Component != "" {
		return e.Component
	}
	if e.RemoteURL != "" {
		return e.RemoteURL
	}
	if e.ToProject != "" {
		label := e.ToProject + ":" + e.ToPath
		if e.ToRef != "" {
			label += "@" + e.ToRef
		}
		return label
	}
	if e.ToPath != "" {
		return e.ToPath
	}
	return "(unknown include)"
}

func looksLikeTemplate(path string) bool {
	p := strings.ToLower(path)
	return strings.Contains(p, "template") ||
		strings.HasPrefix(p, "ci/") ||
		strings.HasPrefix(p, ".gitlab/") ||
		strings.Contains(p, "/templates/") ||
		strings.HasSuffix(p, "-template.yml") ||
		strings.HasSuffix(p, "-template.yaml")
}

func appendUnique(ss []string, s string) []string {
	for _, x := range ss {
		if x == s {
			return ss
		}
	}
	return append(ss, s)
}

// FailOn returns whether the report should fail CI for the given threshold.
func (r *Report) FailOn(threshold string) bool {
	threshold = strings.ToLower(strings.TrimSpace(threshold))
	if threshold == "" {
		return false
	}
	min, ok := severityOrder[Severity(threshold)]
	if !ok {
		return false
	}
	for _, f := range r.Findings {
		if severityOrder[f.Severity] >= min {
			return true
		}
	}
	return false
}

func ParseSeverity(s string) (Severity, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	switch Severity(s) {
	case SeverityCritical, SeverityHigh, SeverityMedium, SeverityLow, SeverityInfo:
		return Severity(s), nil
	default:
		return "", fmt.Errorf("invalid severity %q (critical|high|medium|low|info)", s)
	}
}
