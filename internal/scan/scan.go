package scan

import (
	"context"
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

type Options struct {
	BaseURL         string
	Token           string
	Group           string
	Projects        []string
	IncludeArchived bool
	Concurrency     int
	LocalDir        string
	KnownVars       map[string]string
	FetchRemotes    bool
	Progress        func(string)
	Timeout         time.Duration // 0 = no extra timeout beyond ctx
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
	var glProjects []gitlab.Project
	var err error

	switch {
	case opts.Group != "":
		opts.Progress(fmt.Sprintf("listing projects in group %s…", opts.Group))
		glProjects, err = client.ListGroupProjects(ctx, opts.Group, opts.IncludeArchived)
		if err != nil {
			return nil, fmt.Errorf("list group projects: %w", err)
		}
	case len(opts.Projects) > 0:
		for _, p := range opts.Projects {
			gp, err := client.GetProject(ctx, p)
			if err != nil {
				return nil, fmt.Errorf("get project %s: %w", p, err)
			}
			// Anonymous GET /projects/:id often omits ci_config_path; recover from the
			// parent group listing which still includes file@group/project forms.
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
	engine := resolve.NewEngine(fetcher, resolve.Options{
		FetchRemotes:    opts.FetchRemotes,
		KnownVars:       mergeKnown(opts.BaseURL, opts.KnownVars),
		Concurrency:     opts.Concurrency,
		OnProgress:      opts.Progress,
		DefaultBranches: defaults,
	})

	sem := semaphore.NewWeighted(int64(opts.Concurrency))
	g, gctx := errgroup.WithContext(ctx)
	var mu sync.Mutex
	var warnings []string
	var done atomic.Int64
	total := int64(len(projects))

	for _, p := range projects {
		p := p
		g.Go(func() error {
			if err := sem.Acquire(gctx, 1); err != nil {
				return err
			}
			defer sem.Release(1)
			n := done.Add(1)
			opts.Progress(fmt.Sprintf("[%d/%d] %s", n, total, p.Path))
			if err := engine.ResolveProject(gctx, p); err != nil {
				mu.Lock()
				warnings = append(warnings, fmt.Sprintf("%s: %v", p.Path, err))
				mu.Unlock()
			}
			return nil
		})
	}
	waitErr := g.Wait()

	snap := engine.Snapshot(projects, "gitlab", strings.TrimRight(opts.BaseURL, "/"), opts.Group)
	snap.Meta.CapturedAt = time.Now().UTC()
	snap.Warnings = append(snap.Warnings, warnings...)
	if waitErr != nil || ctx.Err() != nil {
		snap.Meta.Partial = true
		reason := "interrupted"
		if ctx.Err() == context.DeadlineExceeded {
			reason = "timeout"
		} else if waitErr != nil {
			reason = waitErr.Error()
		}
		snap.Meta.PartialReason = reason
		snap.Warnings = append(snap.Warnings, "partial snapshot: "+reason)
	}
	return snap, nil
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
		KnownVars:           opts.KnownVars,
		Concurrency:         opts.Concurrency,
		OnProgress:          opts.Progress,
		RecordTemplatesOnly: true,
		DefaultBranches:     defaults,
	})
	for i, p := range projects {
		if ctx.Err() != nil {
			snap := engine.Snapshot(projects, "local", "", opts.LocalDir)
			snap.Meta.CapturedAt = time.Now().UTC()
			snap.Meta.Partial = true
			snap.Meta.PartialReason = ctx.Err().Error()
			snap.Warnings = append(snap.Warnings, "partial snapshot: "+ctx.Err().Error())
			return snap, nil
		}
		opts.Progress(fmt.Sprintf("[%d/%d] %s", i+1, len(projects), p.Path))
		_ = engine.ResolveProject(ctx, p)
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
		out["CI_SERVER_HOST"] = host
		out["CI_SERVER_FQDN"] = host
	}
	for k, v := range extra {
		out[k] = v
	}
	return out
}
