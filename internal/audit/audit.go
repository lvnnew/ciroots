package audit

import (
	"fmt"
	"sort"
	"strings"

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
	var out []Finding
	n := 0
	for _, e := range snap.Edges {
		if e.Kind != "project" && e.Kind != "component" && e.Kind != "trigger" {
			continue
		}
		if e.Pinned || !e.Moving {
			if e.RefKind == "tag" || e.RefKind == "sha" {
				continue
			}
			if !e.Moving {
				continue
			}
		}
		if e.ToProject == "" && e.Component == "" {
			continue
		}
		n++
		target := includeLabel(e)
		out = append(out, Finding{
			ID:       fmt.Sprintf("unpinned-%d", n),
			Rule:     "unpinned-include",
			Severity: SeverityMedium,
			Project:  e.FromProject,
			File:     e.FromPath,
			Ref:      e.ToRef,
			Message:  fmt.Sprintf("include of %s follows a moving ref instead of a tag/sha", target),
			Evidence: fmt.Sprintf("%s @ %s (%s)", target, e.ToRef, e.RefKind),
		})
	}
	return out
}

func brokenIncludes(snap *snapshot.Snapshot) []Finding {
	var out []Finding
	n := 0
	for _, e := range snap.Edges {
		if !e.Broken {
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
	for _, f := range snap.Files {
		if f.NoCI || f.Forbidden || f.External {
			continue
		}
		if !f.Broken {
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
		if f.NoCI || f.Forbidden || f.External || f.Broken {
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
