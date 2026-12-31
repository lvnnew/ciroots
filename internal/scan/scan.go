package scan

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"
	"golang.org/x/sync/semaphore"

	"github.com/lvnnew/ciroots/internal/gitlab"
	"github.com/lvnnew/ciroots/internal/resolve"
	"github.com/lvnnew/ciroots/internal/snapshot"
)

// ExitPartial is the process exit code when a partial snapshot was written.
const ExitPartial = 3

var errListingTimeout = errors.New("scan timed out while listing projects (increase --timeout or narrow --group/--project)")

type Options struct {
	BaseURL           string
	Token             string
	Group             string
	Projects          []string
	IncludeArchived   bool
	Concurrency       int
	LocalDir          string
	KnownVars         map[string]string
	ExpandProjectVars bool     // opt-in: fetch only referenced project/group CI variables
	TemplateProjects  []string // explicit template repos to walk for unused files
	DiscoverTemplates bool     // auto-walk projects that look like template repos
	CACertFile        string   // PEM CA bundle (also CIROOTS_CA_CERT)
	FetchRemotes      bool
	Progress          func(string)
	Timeout           time.Duration // 0 = no extra timeout beyond ctx
	MaxRateWait       time.Duration // 0 = gitlab.DefaultMaxRateWait (1m)
}

func Run(ctx context.Context, opts Options) (*snapshot.Snapshot, error) {
	if opts.Concurrency <= 0 {
		opts.Concurrency = 8
	}
	progress := opts.Progress
	if progress == nil {
		progress = func(msg string) {
			_, _ = fmt.Fprintln(os.Stderr, msg)
		}
	}
	opts.Progress = progress

	if opts.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, opts.Timeout)
		defer cancel()
	}

	if opts.LocalDir != "" {
		return scanLocal(ctx, opts)
	}
	return scanGitLab(ctx, opts)
}

func scanGitLab(ctx context.Context, opts Options) (*snapshot.Snapshot, error) {
	if opts.Token == "" && len(opts.Projects) == 0 && opts.Group == "" {
		return nil, fmt.Errorf("set CIROOTS_TOKEN / --token, or use --local / --project for public projects")
	}
	client := gitlab.New(opts.BaseURL, opts.Token)
	if opts.MaxRateWait > 0 {
		client.MaxRateWait = opts.MaxRateWait
	}
	if opts.CACertFile != "" {
		if err := client.SetCACertFile(opts.CACertFile); err != nil {
			return nil, err
		}
	}
	client.OnRateLimit = func(wait time.Duration) {
		opts.Progress(fmt.Sprintf("rate limited by GitLab — Retry-After %s", wait.Round(time.Second)))
	}

	var glProjects []gitlab.Project
	var err error

	switch {
	case opts.Group != "":
		opts.Progress(fmt.Sprintf("listing projects in group %s…", opts.Group))
		glProjects, err = client.ListGroupProjects(ctx, opts.Group, opts.IncludeArchived)
		if err != nil {
			return nil, listingErr(ctx, "list group projects", err)
		}
	case len(opts.Projects) > 0:
		for _, p := range opts.Projects {
			gp, err := client.GetProject(ctx, p)
			if err != nil {
				return nil, listingErr(ctx, "get project "+p, err)
			}
			if gp.CIConfigPath == "" {
				if recovered := recoverCIConfigPath(ctx, client, gp.PathWithNamespace); recovered != "" {
					gp.CIConfigPath = recovered
				}
			}
			glProjects = append(glProjects, *gp)
		}
	default:
		return nil, fmt.Errorf("provide --group or --project")
	}

	projects := make([]snapshot.Project, 0, len(glProjects))
	defaults := map[string]string{}
	for _, gp := range glProjects {
		if gp.Archived && !opts.IncludeArchived {
			continue
		}
		ciPath := gp.CIConfigPath
		if ciPath == "" {
			ciPath = resolve.DefaultCIPath
		}
		projects = append(projects, snapshot.Project{
			ID: gp.ID, Path: gp.PathWithNamespace, Name: gp.Name,
			DefaultBranch: gp.DefaultBranch, CIConfigPath: ciPath,
			Archived: gp.Archived, WebURL: gp.WebURL, Description: gp.Description,
		})
		defaults[gp.PathWithNamespace] = gp.DefaultBranch
	}

	opts.Progress(fmt.Sprintf("scanning %d projects…", len(projects)))
	fetcher := gitlab.NewFetcher(client)
	projectIDs := map[string]int64{}
	for _, p := range projects {
		if p.ID != 0 {
			projectIDs[p.Path] = p.ID
		}
	}
	var resolveVar resolve.VarResolver
	if opts.ExpandProjectVars {
		varCache := sync.Map{}
		type cachedVar struct {
			val string
			ok  bool
		}
		resolveVar = func(ctx context.Context, project, key string) (string, bool) {
			cacheKey := project + "|" + key
			if v, ok := varCache.Load(cacheKey); ok {
				cv := v.(cachedVar)
				return cv.val, cv.ok
			}
			if val, err := client.GetProjectVariable(ctx, project, key); err == nil {
				varCache.Store(cacheKey, cachedVar{val: val, ok: true})
				return val, true
			}
			// Walk parent namespaces for group variables (nearest first).
			parts := strings.Split(project, "/")
			for i := len(parts) - 1; i >= 1; i-- {
				group := strings.Join(parts[:i], "/")
				gkey := "group:" + group + "|" + key
				if v, ok := varCache.Load(gkey); ok {
					cv := v.(cachedVar)
					varCache.Store(cacheKey, cv)
					return cv.val, cv.ok
				}
				if val, err := client.GetGroupVariable(ctx, group, key); err == nil {
					cv := cachedVar{val: val, ok: true}
					varCache.Store(gkey, cv)
					varCache.Store(cacheKey, cv)
					return val, true
				}
				varCache.Store(gkey, cachedVar{})
			}
			varCache.Store(cacheKey, cachedVar{})
			return "", false
		}
	}
	engine := resolve.NewEngine(fetcher, resolve.Options{
		FetchRemotes:    opts.FetchRemotes,
		KnownVars:       mergeKnown(opts.BaseURL, opts.KnownVars),
		ResolveVar:      resolveVar,
		BaseURL:         opts.BaseURL,
		Concurrency:     opts.Concurrency,
		OnProgress:      opts.Progress,
		DefaultBranches: defaults,
		ProjectIDs:      projectIDs,
	})

	sem := semaphore.NewWeighted(int64(opts.Concurrency))
	g, gctx := errgroup.WithContext(ctx)
	var mu sync.Mutex
	var warnings []string
	var done atomic.Int64
	var started sync.Map
	total := int64(len(projects))
	var stopReason string

	for _, p := range projects {
		p := p
		g.Go(func() error {
			if err := sem.Acquire(gctx, 1); err != nil {
				return err
			}
			defer sem.Release(1)
			started.Store(p.Path, true)
			n := done.Add(1)
			opts.Progress(fmt.Sprintf("[%d/%d] %s", n, total, p.Path))
			if err := engine.ResolveProject(gctx, p); err != nil {
				if gitlab.IsRateLimited(err) {
					mu.Lock()
					stopReason = "rate_limited"
					mu.Unlock()
					return err
				}
				if resolve.IsAbort(err) {
					mu.Lock()
					if stopReason == "" {
						if errors.Is(err, context.DeadlineExceeded) || (gctx.Err() == context.DeadlineExceeded) {
							stopReason = "timeout"
						} else {
							stopReason = "interrupted"
						}
					}
					mu.Unlock()
					return err
				}
				mu.Lock()
				warnings = append(warnings, fmt.Sprintf("%s: %v", p.Path, err))
				mu.Unlock()
			}
			return nil
		})
	}
	waitErr := g.Wait()

	if opts.DiscoverTemplates || len(opts.TemplateProjects) > 0 {
		discover := opts.DiscoverTemplates
		if len(opts.TemplateProjects) > 0 {
			discover = true
		}
		if discover && waitErr == nil && ctx.Err() == nil {
			discoverTemplateOrphans(ctx, client, engine, projects, opts.TemplateProjects, opts.Progress)
		}
	}

	snap := engine.Snapshot(projects, "gitlab", strings.TrimRight(opts.BaseURL, "/"), opts.Group)
	snap.Meta.CapturedAt = time.Now().UTC()
	snap.Warnings = append(snap.Warnings, warnings...)

	partial := waitErr != nil || ctx.Err() != nil || stopReason != ""
	if partial {
		reason := stopReason
		if reason == "" {
			reason = "interrupted"
			if ctx.Err() == context.DeadlineExceeded {
				reason = "timeout"
			} else if gitlab.IsRateLimited(waitErr) {
				reason = "rate_limited"
			} else if waitErr != nil && resolve.IsAbort(waitErr) {
				if errors.Is(waitErr, context.DeadlineExceeded) {
					reason = "timeout"
				}
			} else if waitErr != nil {
				reason = waitErr.Error()
			}
		}
		for _, p := range projects {
			if _, ok := started.Load(p.Path); !ok {
				engine.MarkProjectNotScanned(p, reason)
			}
		}
		// Rebuild so NotScanned placeholders are included.
		snap = engine.Snapshot(projects, "gitlab", strings.TrimRight(opts.BaseURL, "/"), opts.Group)
		snap.Meta.CapturedAt = time.Now().UTC()
		snap.Warnings = append(snap.Warnings, warnings...)
		snap.Meta.Partial = true
		snap.Meta.PartialReason = reason
		snap.Warnings = append(snap.Warnings, "partial snapshot: "+reason)
		markIncompleteFiles(snap, reason)
	}
	return snap, nil
}

// listingErr explains failures that leave no project list, so no partial snapshot.
func listingErr(ctx context.Context, op string, err error) error {
	switch {
	case gitlab.IsRateLimited(err):
		return listingRateLimitErr(err)
	// Only the scan deadline counts; a single slow request also reports DeadlineExceeded.
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return errListingTimeout
	}
	return fmt.Errorf("%s: %w", op, err)
}

func listingRateLimitErr(err error) error {
	wait := gitlab.RateLimitRetryAfter(err).Round(time.Second)
	return fmt.Errorf("GitLab rate limited while listing projects (Retry-After %s). Set CIROOTS_TOKEN for a higher quota: %w", wait, err)
}

func markIncompleteFiles(snap *snapshot.Snapshot, reason string) {
	for i := range snap.Files {
		f := &snap.Files[i]
		if f.NotScanned {
			continue
		}
		// Convert abort-flavored broken markers if any slipped through.
		if f.Broken && (strings.Contains(f.Error, "context canceled") ||
			strings.Contains(f.Error, "context deadline") ||
			strings.Contains(f.Error, "rate limited") ||
			strings.Contains(f.Error, "not scanned")) {
			f.Broken = false
			f.NotScanned = true
			if !strings.HasPrefix(f.Error, "not scanned:") {
				f.Error = "not scanned: " + reason
			}
		}
	}
}

func scanLocal(ctx context.Context, opts Options) (*snapshot.Snapshot, error) {
	opts.Progress("discovering local checkouts…")
	store, projects, err := gitlab.DiscoverWalk(opts.LocalDir)
	if err != nil {
		return nil, err
	}
	if len(opts.Projects) > 0 {
		allow := map[string]struct{}{}
		for _, p := range opts.Projects {
			allow[p] = struct{}{}
		}
		var filtered []snapshot.Project
		for _, p := range projects {
			if _, ok := allow[p.Path]; ok {
				filtered = append(filtered, p)
			}
		}
		projects = filtered
	}
	defaults := map[string]string{}
	for _, p := range projects {
		defaults[p.Path] = p.DefaultBranch
	}
	engine := resolve.NewEngine(store, resolve.Options{
		KnownVars:           mergeKnown("", opts.KnownVars),
		Concurrency:         opts.Concurrency,
		OnProgress:          opts.Progress,
		RecordTemplatesOnly: true,
		DefaultBranches:     defaults,
	})
	var started int
	for i, p := range projects {
		if ctx.Err() != nil {
			reason := "interrupted"
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				reason = "timeout"
			}
			for _, rest := range projects[started:] {
				engine.MarkProjectNotScanned(rest, reason)
			}
			snap := engine.Snapshot(projects, "local", "", opts.LocalDir)
			snap.Meta.CapturedAt = time.Now().UTC()
			snap.Meta.Partial = true
			snap.Meta.PartialReason = reason
			snap.Warnings = append(snap.Warnings, "partial snapshot: "+reason)
			markIncompleteFiles(snap, reason)
			return snap, nil
		}
		opts.Progress(fmt.Sprintf("[%d/%d] %s", i+1, len(projects), p.Path))
		started = i + 1
		if err := engine.ResolveProject(ctx, p); err != nil && resolve.IsAbort(err) {
			reason := "interrupted"
			if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
				reason = "timeout"
			}
			for _, rest := range projects[started:] {
				engine.MarkProjectNotScanned(rest, reason)
			}
			snap := engine.Snapshot(projects, "local", "", opts.LocalDir)
			snap.Meta.CapturedAt = time.Now().UTC()
			snap.Meta.Partial = true
			snap.Meta.PartialReason = reason
			snap.Warnings = append(snap.Warnings, "partial snapshot: "+reason)
			markIncompleteFiles(snap, reason)
			return snap, nil
		}
	}
	if opts.DiscoverTemplates || len(opts.TemplateProjects) > 0 {
		discoverLocalTemplateOrphans(opts.LocalDir, store, engine, projects, opts.TemplateProjects, opts.Progress)
	}
	snap := engine.Snapshot(projects, "local", "", opts.LocalDir)
	snap.Meta.CapturedAt = time.Now().UTC()
	return snap, nil
}

func recoverCIConfigPath(ctx context.Context, client *gitlab.Client, projectPath string) string {
	parts := strings.Split(strings.Trim(projectPath, "/"), "/")
	if len(parts) < 2 {
		return ""
	}
	parent := strings.Join(parts[:len(parts)-1], "/")
	listed, err := client.ListGroupProjects(ctx, parent, true)
	if err != nil {
		return ""
	}
	for _, p := range listed {
		if p.PathWithNamespace == projectPath && p.CIConfigPath != "" {
			return p.CIConfigPath
		}
	}
	return ""
}

func mergeKnown(baseURL string, extra map[string]string) map[string]string {
	out := map[string]string{}
	baseURL = strings.TrimRight(baseURL, "/")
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
	for k, v := range extra {
		out[k] = v
	}
	return out
}
