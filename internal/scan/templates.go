package scan

import (
	"context"
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"strings"

	"github.com/lvnnew/ciroots/internal/gitlab"
	"github.com/lvnnew/ciroots/internal/resolve"
	"github.com/lvnnew/ciroots/internal/snapshot"
)

// looksLikeCITemplatePath filters noise from non-CI YAML in template repos.
func looksLikeCITemplatePath(p string) bool {
	p = strings.ToLower(strings.ReplaceAll(p, "\\", "/"))
	base := path.Base(p)
	switch base {
	case "docker-compose.yml", "docker-compose.yaml",
		"compose.yml", "compose.yaml",
		".pre-commit-config.yaml", "action.yml", "action.yaml",
		"chart.yaml", "values.yaml", "values.yml":
		return false
	}
	if strings.Contains(p, "/charts/") || strings.HasPrefix(p, "charts/") {
		return false
	}
	if !(strings.HasSuffix(p, ".yml") || strings.HasSuffix(p, ".yaml")) {
		return false
	}
	return strings.Contains(p, "template") ||
		strings.HasPrefix(p, "ci/") ||
		strings.HasPrefix(p, ".gitlab/") ||
		strings.Contains(p, "/templates/") ||
		strings.HasPrefix(p, "templates/") ||
		base == ".gitlab-ci.yml"
}

func isTemplateProject(p snapshot.Project, explicit map[string]struct{}) bool {
	if _, ok := explicit[p.Path]; ok {
		return true
	}
	low := strings.ToLower(p.Path + " " + p.Name)
	return strings.Contains(low, "template") || strings.Contains(low, "ci-templates")
}

// discoverTemplateOrphans walks template-project trees and registers YAML not reached by includes.
func discoverTemplateOrphans(ctx context.Context, client *gitlab.Client, engine *resolve.Engine, projects []snapshot.Project, explicit []string, progress func(string)) {
	allow := map[string]struct{}{}
	for _, p := range explicit {
		allow[p] = struct{}{}
	}
	for _, p := range projects {
		if ctx.Err() != nil {
			return
		}
		if !isTemplateProject(p, allow) {
			continue
		}
		ref := p.DefaultBranch
		if ref == "" {
			ref = "HEAD"
		}
		progress(fmt.Sprintf("walking template tree %s…", p.Path))
		entries, err := client.ListTree(ctx, p.Path, "", ref, true)
		if err != nil {
			engine.Warn(fmt.Sprintf("template walk %s: %v", p.Path, err))
			continue
		}
		for _, ent := range entries {
			if ent.Type != "blob" {
				continue
			}
			if !looksLikeCITemplatePath(ent.Path) {
				continue
			}
			engine.RegisterOrphanTemplate(p.Path, ent.Path, ref)
		}
	}
}

func discoverLocalTemplateOrphans(root string, store *gitlab.LocalStore, engine *resolve.Engine, projects []snapshot.Project, explicit []string, progress func(string)) {
	allow := map[string]struct{}{}
	for _, p := range explicit {
		allow[p] = struct{}{}
	}
	_ = root
	for _, p := range projects {
		if !isTemplateProject(p, allow) {
			continue
		}
		ref := p.DefaultBranch
		if ref == "" {
			ref = "HEAD"
		}
		dir, ok := store.ProjectDir(p.Path)
		if !ok {
			continue
		}
		progress(fmt.Sprintf("walking local template tree %s…", p.Path))
		_ = filepath.WalkDir(dir, func(fp string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			rel, err := filepath.Rel(dir, fp)
			if err != nil {
				return nil
			}
			rel = filepath.ToSlash(rel)
			if !looksLikeCITemplatePath(rel) {
				return nil
			}
			engine.RegisterOrphanTemplate(p.Path, rel, ref)
			return nil
		})
	}
}
