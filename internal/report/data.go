// Package report renders a snapshot and its audit findings as a dashboard.
package report

import (
	"sort"
	"strings"
	"time"

	"github.com/lvnnew/ciroots/internal/audit"
	"github.com/lvnnew/ciroots/internal/query"
	"github.com/lvnnew/ciroots/internal/snapshot"
)

// ReportData is the JSON payload of the HTML report and of `report --format json`.
type ReportData struct {
	ToolVersion        string `json:"tool_version,omitempty"`
	Source             string `json:"source"`
	BaseURL            string `json:"base_url,omitempty"`
	GroupPath          string `json:"group_path,omitempty"`
	CapturedAt         string `json:"captured_at,omitempty"`
	Partial            bool   `json:"partial,omitempty"`
	PartialReason      string `json:"partial_reason,omitempty"`
	UnresolvedIncludes int    `json:"unresolved_includes,omitempty"`
	UnresolvedWarning  string `json:"unresolved_warning,omitempty"`

	ProjectCount   int `json:"project_count"`
	FileCount      int `json:"file_count"`
	EdgeCount      int `json:"edge_count"`
	FindingCount   int `json:"finding_count"`
	MovingIncludes int `json:"moving_includes"`
	PinnedIncludes int `json:"pinned_includes"`
	BrokenIncludes int `json:"broken_includes"`

	SeverityCounts map[string]int  `json:"severity_counts"`
	Projects       []ProjectRow    `json:"projects"`
	Files          []snapshot.File `json:"files"`
	Edges          []snapshot.Edge `json:"edges"`
	Templates      []Template      `json:"templates"`
	Findings       []audit.Finding `json:"findings"`
	Warnings       []string        `json:"warnings"`
}

// ProjectRow is a scanned project, or an external one known only through includes.
type ProjectRow struct {
	snapshot.Project
	External bool `json:"external,omitempty"`
	Files    int  `json:"files"`
	Jobs     int  `json:"jobs"`
	Includes int  `json:"includes"` // outbound includes leaving the project
	UsedBy   int  `json:"used_by"`  // distinct other projects including from it
	Findings int  `json:"findings"`
}

// Template is one include target aggregated over all refs.
type Template struct {
	ID        string   `json:"id"`
	Label     string   `json:"label"`
	Project   string   `json:"project,omitempty"`
	Path      string   `json:"path,omitempty"`
	Kinds     []string `json:"kinds"`
	Consumers []string `json:"consumers"`
	Uses      int      `json:"uses"`
	Refs      []RefUse `json:"refs"` // same-project local includes are not listed
	Shared    bool     `json:"shared,omitempty"`
	Moving    int      `json:"moving"`
	Pinned    int      `json:"pinned"`
	Broken    int      `json:"broken"`
}

// RefUse counts how often a target is included at one ref.
type RefUse struct {
	Ref     string `json:"ref"`
	RefKind string `json:"ref_kind,omitempty"`
	Count   int    `json:"count"`
	Pinned  bool   `json:"pinned,omitempty"`
	Moving  bool   `json:"moving,omitempty"`
}

// Build assembles the report payload. It does not modify snap; a nil rep runs the audit.
func Build(snap *snapshot.Snapshot, rep *audit.Report) *ReportData {
	if snap == nil {
		snap = &snapshot.Snapshot{}
	}
	if rep == nil {
		rep = audit.Run(snap)
	}

	d := &ReportData{
		ToolVersion:        snap.Meta.ToolVersion,
		Source:             snap.Meta.Source,
		BaseURL:            snap.Meta.BaseURL,
		GroupPath:          snap.Meta.GroupPath,
		Partial:            snap.Meta.Partial,
		PartialReason:      snap.Meta.PartialReason,
		UnresolvedIncludes: query.CountUnresolvedIncludes(snap),
		ProjectCount:       len(snap.Projects),
		FileCount:          len(snap.Files),
		EdgeCount:          len(snap.Edges),
		FindingCount:       len(rep.Findings),
		SeverityCounts:     map[string]int{},
		Files:              append([]snapshot.File{}, snap.Files...),
		Edges:              append([]snapshot.Edge{}, snap.Edges...),
		Findings:           append([]audit.Finding{}, rep.Findings...),
		Warnings:           append([]string{}, snap.Warnings...),
	}
	if !snap.Meta.CapturedAt.IsZero() {
		d.CapturedAt = snap.Meta.CapturedAt.UTC().Format(time.RFC3339)
	}
	if d.UnresolvedIncludes > 0 {
		d.UnresolvedWarning = query.UnresolvedWarning(d.UnresolvedIncludes)
		d.Warnings = append(d.Warnings, d.UnresolvedWarning)
	}
	for _, f := range d.Findings {
		d.SeverityCounts[string(f.Severity)]++
	}

	normalizeEdges(d)
	d.Projects = projectRows(snap, d)
	d.Templates = templates(d.Edges)
	return d
}

// normalizeEdges fills source fields the resolver leaves empty and marks
// includes of unreadable files as broken.
func normalizeEdges(d *ReportData) {
	brokenFiles := map[string]string{}
	for _, f := range d.Files {
		if f.Broken {
			brokenFiles[f.Key] = f.Error
		}
	}
	noCI := map[string]bool{}
	forbidden := map[string]bool{}
	notScannedKeys := map[string]bool{}
	for _, f := range d.Files {
		if f.NoCI {
			noCI[f.Key] = true
		}
		if f.Forbidden {
			forbidden[f.Key] = true
		}
		if f.NotScanned {
			notScannedKeys[f.Key] = true
		}
	}
	for i := range d.Edges {
		e := &d.Edges[i]
		if project, ref, path, ok := snapshot.ParseFileKey(e.FromKey); ok {
			if e.FromProject == "" {
				e.FromProject = project
			}
			if e.FromPath == "" {
				e.FromPath = path
			}
			if e.FromRef == "" {
				e.FromRef = ref
			}
		}
		notScanned := notScannedKeys[e.ToKey]
		// Never treat missing default CI / 403 / not-scanned as broken include edges.
		if !noCI[e.ToKey] && !forbidden[e.ToKey] && !notScanned {
			if msg, ok := brokenFiles[e.ToKey]; ok && !e.Broken {
				e.Broken = true
				e.Error = msg
			}
		}
		isGitLabTmpl := e.Kind == "template" || (e.Extra != nil && e.Extra["gitlab_template"] == "1")
		if !isGitLabTmpl {
			if e.Moving {
				d.MovingIncludes++
			}
			if e.Pinned {
				d.PinnedIncludes++
			}
		}
		if e.Broken && !notScanned {
			d.BrokenIncludes++
		}
	}
}

func projectRows(snap *snapshot.Snapshot, d *ReportData) []ProjectRow {
	rows := map[string]*ProjectRow{}
	usedBy := map[string]map[string]bool{}
	row := func(path string) *ProjectRow {
		r := rows[path]
		if r == nil {
			r = &ProjectRow{Project: snapshot.Project{Path: path}, External: true}
			rows[path] = r
		}
		return r
	}
	for _, p := range snap.Projects {
		r := row(p.Path)
		r.Project, r.External = p, false
	}
	for _, f := range d.Files {
		r := row(f.ProjectPath)
		r.Files++
		r.Jobs += len(f.Jobs)
	}
	for _, e := range d.Edges {
		if e.ToProject == e.FromProject {
			continue
		}
		row(e.FromProject).Includes++
		if e.ToProject == "" || strings.Contains(e.ToProject, "$") {
			continue
		}
		row(e.ToProject)
		if usedBy[e.ToProject] == nil {
			usedBy[e.ToProject] = map[string]bool{}
		}
		usedBy[e.ToProject][e.FromProject] = true
	}
	for _, f := range d.Findings {
		if r := rows[f.Project]; r != nil {
			r.Findings++
		}
	}

	out := make([]ProjectRow, 0, len(rows))
	for path, r := range rows {
		r.UsedBy = len(usedBy[path])
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

func templates(edges []snapshot.Edge) []Template {
	type agg struct {
		t         Template
		kinds     map[string]bool
		consumers map[string]bool
		refs      map[RefUse]int
	}
	byID := map[string]*agg{}

	for _, e := range edges {
		var t Template
		ref, local := e.ToRef, false
		isGitLabTmpl := e.Kind == "template" || (e.Extra != nil && e.Extra["gitlab_template"] == "1")
		switch {
		case isGitLabTmpl:
			name := ""
			if e.Extra != nil {
				name = e.Extra["template"]
			}
			if name == "" {
				name = e.ToPath
			}
			name = strings.TrimSuffix(strings.TrimSuffix(name, ".gitlab-ci.yml"), ".yml")
			t = Template{
				ID: "template:" + name, Label: name + " (GitLab template)",
				Project: "gitlab-org/gitlab", Path: name, Shared: true,
			}
			ref = ""
			local = true // keep master chip out of refs
		case e.Component != "":
			name, version, _ := strings.Cut(e.Component, "@")
			t = Template{ID: "component:" + name, Label: name, Shared: true}
			ref = version
		case e.RemoteURL != "":
			t = Template{ID: "remote:" + e.RemoteURL, Label: e.RemoteURL, Shared: true}
		case e.ToPath != "":
			project := e.ToProject
			if project == "" {
				project = e.FromProject
			}
			t = Template{ID: "file:" + project + ":" + e.ToPath, Label: project + ":" + e.ToPath, Project: project, Path: e.ToPath}
			local = project == e.FromProject && (e.RefKind == "n/a" || e.ToProject == "")
			t.Shared = project != e.FromProject
		default:
			continue
		}

		a := byID[t.ID]
		if a == nil {
			a = &agg{t: t, kinds: map[string]bool{}, consumers: map[string]bool{}, refs: map[RefUse]int{}}
			byID[t.ID] = a
		}
		a.t.Shared = a.t.Shared || t.Shared
		a.t.Uses++
		a.kinds[e.Kind] = true
		a.consumers[e.FromProject] = true
		if !isGitLabTmpl {
			if e.Moving {
				a.t.Moving++
			}
			if e.Pinned {
				a.t.Pinned++
			}
		}
		if e.Broken {
			a.t.Broken++
		}
		if !local {
			if ref == "" {
				ref = "(default)"
			}
			a.refs[RefUse{Ref: ref, RefKind: e.RefKind, Pinned: e.Pinned, Moving: e.Moving}]++
		}
	}

	out := make([]Template, 0, len(byID))
	for _, a := range byID {
		a.t.Kinds = sortedKeys(a.kinds)
		a.t.Consumers = sortedKeys(a.consumers)
		a.t.Refs = make([]RefUse, 0, len(a.refs))
		for r, n := range a.refs {
			r.Count = n
			a.t.Refs = append(a.t.Refs, r)
		}
		sort.Slice(a.t.Refs, func(i, j int) bool {
			x, y := a.t.Refs[i], a.t.Refs[j]
			if x.Count != y.Count {
				return x.Count > y.Count
			}
			if x.Ref != y.Ref {
				return x.Ref < y.Ref
			}
			return x.RefKind < y.RefKind
		})
		out = append(out, a.t)
	}
	sort.Slice(out, func(i, j int) bool {
		if len(out[i].Consumers) != len(out[j].Consumers) {
			return len(out[i].Consumers) > len(out[j].Consumers)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func sortedKeys(set map[string]bool) []string {
	keys := make([]string, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
