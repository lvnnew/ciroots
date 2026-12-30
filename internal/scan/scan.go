package scan

import (
	"context"
	"fmt"
	"strings"
	"sync"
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
}

func Run(ctx context.Context, opts Options) (*snapshot.Snapshot, error) {
	if opts.Concurrency <= 0 {
		opts.Concurrency = 8
	}
	if opts.LocalDir != "" {
		return scanLocal(ctx, opts)
	}
	if opts.Token == "" && len(opts.Projects) == 0 && opts.Group == "" {
		return nil, fmt.Errorf("set CIROOTS_TOKEN / --token, or use --local")
	}
	client := gitlab.New(opts.BaseURL, opts.Token)
	var glProjects []gitlab.Project
	var err error

	switch {
	case opts.Group != "":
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
			glProjects = append(glProjects, *gp)
		}
	default:
		return nil, fmt.Errorf("provide --group or --project")
	}

	projects := make([]snapshot.Project, 0, len(glProjects))
	for _, gp := range glProjects {
		if gp.Archived && !opts.IncludeArchived {
			continue
		}
		ciPath := gp.CIConfigPath
		if ciPath == "" {
			ciPath = resolve.DefaultCIPath
		}
		projects = append(projects, snapshot.Project{
			ID:            gp.ID,
			Path:          gp.PathWithNamespace,
			Name:          gp.Name,
			DefaultBranch: gp.DefaultBranch,
			CIConfigPath:  ciPath,
			Archived:      gp.Archived,
			WebURL:        gp.WebURL,
			Description:   gp.Description,
		})
	}

	fetcher := gitlab.NewFetcher(client)
	engine := resolve.NewEngine(fetcher, resolve.Options{
		FetchRemotes: opts.FetchRemotes,
		KnownVars:    mergeKnown(opts.BaseURL, opts.KnownVars),
		Concurrency:  opts.Concurrency,
		OnProgress:   opts.Progress,
	})

	sem := semaphore.NewWeighted(int64(opts.Concurrency))
	g, gctx := errgroup.WithContext(ctx)
	var mu sync.Mutex
	var warnings []string

	for _, p := range projects {
		p := p
		g.Go(func() error {
			if err := sem.Acquire(gctx, 1); err != nil {
				return err
			}
			defer sem.Release(1)
			if opts.Progress != nil {
				opts.Progress("scan " + p.Path)
			}
			if err := engine.ResolveProject(gctx, p); err != nil {
				mu.Lock()
				warnings = append(warnings, fmt.Sprintf("%s: %v", p.Path, err))
				mu.Unlock()
			}
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return nil, err
	}

	snap := engine.Snapshot(projects, "gitlab", strings.TrimRight(opts.BaseURL, "/"), opts.Group)
	snap.Meta.CapturedAt = time.Now().UTC()
	snap.Warnings = append(snap.Warnings, warnings...)
	return snap, nil
}

func scanLocal(ctx context.Context, opts Options) (*snapshot.Snapshot, error) {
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
	engine := resolve.NewEngine(store, resolve.Options{
		KnownVars:   opts.KnownVars,
		Concurrency: opts.Concurrency,
		OnProgress:  opts.Progress,
	})
	for _, p := range projects {
		if opts.Progress != nil {
			opts.Progress("scan " + p.Path)
		}
		_ = engine.ResolveProject(ctx, p)
	}
	snap := engine.Snapshot(projects, "local", "", opts.LocalDir)
	snap.Meta.CapturedAt = time.Now().UTC()
	return snap, nil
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
