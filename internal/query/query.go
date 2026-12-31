package query

import (
	"fmt"
	"sort"
	"strings"

	"github.com/lvnnew/ciroots/internal/snapshot"
)

// Usage describes one consumer of a template/file/job.
type Usage struct {
	ConsumerProject string   `json:"consumer_project"`
	ConsumerFile    string   `json:"consumer_file"`
	ConsumerRef     string   `json:"consumer_ref,omitempty"`
	Chain           []string `json:"chain"` // file keys from consumer root → target
	EdgeKind        string   `json:"edge_kind"`
	ToRef           string   `json:"to_ref,omitempty"`
	RefKind         string   `json:"ref_kind,omitempty"`
	Pinned          bool     `json:"pinned"`
	Moving          bool     `json:"moving"`
	Job             string   `json:"job,omitempty"`
	ViaExtends      bool     `json:"via_extends,omitempty"`
	ViaReference    bool     `json:"via_reference,omitempty"`
}

// ParseTarget parses "project:file[.job]" or "file" or "project:file".
func ParseTarget(s string) (project, file, job string) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", "", ""
	}
	// project:path/to.yml.job or project:path/to.yml
	if i := strings.Index(s, ":"); i >= 0 {
		project = s[:i]
		rest := s[i+1:]
		// job after last . if looks like job (no slash after last dot segment that is yml)
		if strings.HasSuffix(rest, ".yml") || strings.HasSuffix(rest, ".yaml") {
			file = rest
			return project, file, ""
		}
		// try split job: path.yml.jobname
		for _, ext := range []string{".yml.", ".yaml."} {
			if j := strings.LastIndex(rest, ext); j >= 0 {
				file = rest[:j+len(ext)-1]
				job = rest[j+len(ext):]
				return project, file, job
			}
		}
		file = rest
		return project, file, ""
	}
	file = s
	return "", file, ""
}

// WhoUses finds consumers of a template file (and optional job).
func WhoUses(snap *snapshot.Snapshot, target string) ([]Usage, error) {
	project, file, job := ParseTarget(target)
	idx := snap.Index()

	var targetKeys []string
	for _, f := range snap.Files {
		if file != "" && f.Path != file && !strings.HasSuffix(f.Path, "/"+file) && f.Path != strings.TrimPrefix(file, "/") {
			// also allow template name match
			if !strings.Contains(f.Path, file) {
				continue
			}
		}
		if project != "" && f.ProjectPath != project {
			continue
		}
		if file == "" {
			continue
		}
		// Prefer exact path match
		if f.Path == file || strings.HasSuffix(f.Path, "/"+file) {
			targetKeys = append(targetKeys, f.Key)
		}
	}
	// If looking up by project only path mismatch — match path exactly
	if len(targetKeys) == 0 {
		for _, f := range snap.Files {
			if project != "" && f.ProjectPath != project {
				continue
			}
			if file != "" && f.Path != file {
				continue
			}
			targetKeys = append(targetKeys, f.Key)
		}
	}
	if len(targetKeys) == 0 {
		// Match edges by to_project/to_path even if file missing (broken)
		return whoUsesFromEdges(snap, project, file, job)
	}

	targetSet := map[string]struct{}{}
	for _, k := range targetKeys {
		targetSet[k] = struct{}{}
	}

	var usages []Usage
	seen := map[string]struct{}{}

	for _, tk := range targetKeys {
		for _, e := range idx.InEdges[tk] {
			chain := buildChain(idx, e.FromKey, tk)
			u := Usage{
				ConsumerProject: e.FromProject,
				ConsumerFile:    e.FromPath,
				ConsumerRef:     e.FromRef,
				Chain:           chain,
				EdgeKind:        e.Kind,
				ToRef:           e.ToRef,
				RefKind:         e.RefKind,
				Pinned:          e.Pinned,
				Moving:          e.Moving,
				Job:             e.ConsumerJob,
			}
			if job != "" {
				u.Job = job
				if !jobUsedInFile(idx, e.FromKey, job) && !jobDefinedIn(idx, tk, job) {
					// still include but mark via extends/reference if found
					if via := findJobLink(idx, e.FromKey, job); via != nil {
						u.ViaExtends = via.extends
						u.ViaReference = via.reference
					}
				}
			}
			id := u.ConsumerProject + "|" + u.ConsumerFile + "|" + tk + "|" + u.Job
			if _, ok := seen[id]; ok {
				continue
			}
			seen[id] = struct{}{}
			usages = append(usages, u)
		}
		// Also walk transitive consumers
		for _, up := range transitiveConsumers(idx, tk) {
			id := up.ConsumerProject + "|" + up.ConsumerFile + "|" + tk + "|transitive"
			if _, ok := seen[id]; ok {
				continue
			}
			seen[id] = struct{}{}
			usages = append(usages, up)
		}
	}

	sort.Slice(usages, func(i, j int) bool {
		if usages[i].ConsumerProject != usages[j].ConsumerProject {
			return usages[i].ConsumerProject < usages[j].ConsumerProject
		}
		return usages[i].ConsumerFile < usages[j].ConsumerFile
	})
	return usages, nil
}

func whoUsesFromEdges(snap *snapshot.Snapshot, project, file, job string) ([]Usage, error) {
	var usages []Usage
	for _, e := range snap.Edges {
		if project != "" && e.ToProject != project {
			continue
		}
		if file != "" && e.ToPath != file && !strings.HasSuffix(e.ToPath, "/"+file) {
			continue
		}
		usages = append(usages, Usage{
			ConsumerProject: e.FromProject,
			ConsumerFile:    e.FromPath,
			ConsumerRef:     e.FromRef,
			Chain:           []string{e.FromKey, e.ToKey},
			EdgeKind:        e.Kind,
			ToRef:           e.ToRef,
			RefKind:         e.RefKind,
			Pinned:          e.Pinned,
			Moving:          e.Moving,
			Job:             firstNonEmpty(job, e.ConsumerJob),
		})
	}
	return usages, nil
}

type ProjectUse struct {
	Project   string   `json:"project"`
	Templates []string `json:"templates"` // file keys or project:path@ref
	Count     int      `json:"count"`
}

// WhatUses lists templates/files a project includes (outbound).
func WhatUses(snap *snapshot.Snapshot, project string) (*ProjectUse, error) {
	project = strings.TrimSpace(project)
	idx := snap.Index()
	if _, ok := idx.ByPath[project]; !ok {
		for p := range idx.ByPath {
			if strings.HasSuffix(p, "/"+project) || p == project {
				project = p
				break
			}
		}
	}
	seen := map[string]struct{}{}
	var templates []string
	for _, e := range snap.Edges {
		if e.FromProject != project {
			continue
		}
		label := e.ToKey
		if label == "" {
			if e.Component != "" {
				label = "component:" + e.Component
			} else if e.RemoteURL != "" {
				label = "remote:" + e.RemoteURL
			} else if e.ToProject != "" {
				label = e.ToProject + ":" + e.ToPath
				if e.ToRef != "" {
					label += "@" + e.ToRef
				}
			} else {
				label = e.ToPath
			}
		}
		if _, ok := seen[label]; ok {
			continue
		}
		seen[label] = struct{}{}
		templates = append(templates, label)
	}
	sort.Strings(templates)
	return &ProjectUse{Project: project, Templates: templates, Count: len(templates)}, nil
}

// GraphDOT / GraphMermaid
func GraphMermaid(snap *snapshot.Snapshot, focus string) string {
	var b strings.Builder
	b.WriteString("flowchart LR\n")
	nodes := map[string]string{} // id -> label
	idOf := func(key string) string {
		if key == "" {
			return "unknown"
		}
		safe := strings.NewReplacer("/", "_", "@", "_", ":", "_", ".", "_", "-", "_").Replace(key)
		if len(safe) > 60 {
			safe = safe[:60]
		}
		if _, ok := nodes[safe]; !ok {
			label := key
			if p, r, path, ok := snapshot.ParseFileKey(key); ok {
				label = p + ":" + path
				if r != "" && r != "HEAD" {
					label += "@" + r
				}
			}
			nodes[safe] = label
		}
		return safe
	}
	focus = strings.TrimSpace(focus)
	for _, e := range snap.Edges {
		if focus != "" && !strings.Contains(e.FromProject, focus) && !strings.Contains(e.ToProject, focus) &&
			!strings.Contains(e.FromKey, focus) && !strings.Contains(e.ToKey, focus) {
			continue
		}
		from := idOf(e.FromKey)
		to := e.ToKey
		if to == "" {
			to = "ext_" + e.ID
			nodes[to] = firstNonEmpty(e.Component, e.RemoteURL, e.ToProject+":"+e.ToPath)
		} else {
			to = idOf(to)
		}
		label := e.Kind
		if e.ToRef != "" {
			label += ":" + e.ToRef
		}
		fmt.Fprintf(&b, "  %s-->|%s|%s\n", from, label, to)
	}
	for id, label := range nodes {
		fmt.Fprintf(&b, "  %s[\"%s\"]\n", id, escapeMermaid(label))
	}
	return b.String()
}

func GraphDOT(snap *snapshot.Snapshot, focus string) string {
	var b strings.Builder
	b.WriteString("digraph ciroots {\n  rankdir=LR;\n  node [shape=box,fontname=\"Helvetica\"];\n")
	focus = strings.TrimSpace(focus)
	for _, e := range snap.Edges {
		if focus != "" && !strings.Contains(e.FromProject, focus) && !strings.Contains(e.ToProject, focus) {
			continue
		}
		from := e.FromKey
		to := e.ToKey
		if to == "" {
			to = firstNonEmpty(e.Component, e.RemoteURL, e.ToProject+":"+e.ToPath)
		}
		fmt.Fprintf(&b, "  %q -> %q [label=%q];\n", from, to, e.Kind)
	}
	b.WriteString("}\n")
	return b.String()
}

func buildChain(idx *snapshot.Index, from, to string) []string {
	// BFS parents from `to` toward roots, then reverse path that includes from
	type node struct {
		key  string
		prev int
	}
	queue := []node{{key: to, prev: -1}}
	seen := map[string]int{to: 0}
	found := -1
	for i := 0; i < len(queue); i++ {
		cur := queue[i]
		if cur.key == from {
			found = i
			break
		}
		for _, e := range idx.InEdges[cur.key] {
			if _, ok := seen[e.FromKey]; ok {
				continue
			}
			seen[e.FromKey] = len(queue)
			queue = append(queue, node{key: e.FromKey, prev: i})
		}
	}
	if found < 0 {
		return []string{from, to}
	}
	// Walk prev from consumer (from) back toward target (to) → already consumer→target.
	var chain []string
	for i := found; i >= 0; i = queue[i].prev {
		chain = append(chain, queue[i].key)
		if queue[i].prev < 0 {
			break
		}
	}
	return chain
}

func transitiveConsumers(idx *snapshot.Index, targetKey string) []Usage {
	var out []Usage
	seen := map[string]struct{}{targetKey: {}}
	queue := []string{targetKey}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, e := range idx.InEdges[cur] {
			if _, ok := seen[e.FromKey]; ok {
				continue
			}
			seen[e.FromKey] = struct{}{}
			queue = append(queue, e.FromKey)
			if cur == targetKey {
				continue // direct already handled
			}
			out = append(out, Usage{
				ConsumerProject: e.FromProject,
				ConsumerFile:    e.FromPath,
				ConsumerRef:     e.FromRef,
				Chain:           buildChain(idx, e.FromKey, targetKey),
				EdgeKind:        e.Kind + "+transitive",
				ToRef:           e.ToRef,
				RefKind:         e.RefKind,
				Pinned:          e.Pinned,
				Moving:          e.Moving,
			})
		}
	}
	return out
}

type jobLink struct{ extends, reference bool }

func jobUsedInFile(idx *snapshot.Index, fileKey, job string) bool {
	f := idx.ByKey[fileKey]
	if f == nil {
		return false
	}
	for _, j := range f.Jobs {
		for _, e := range j.Extends {
			if e == job || strings.TrimPrefix(e, ".") == strings.TrimPrefix(job, ".") {
				return true
			}
		}
		for _, r := range j.References {
			if strings.HasPrefix(r, job+"/") || r == job {
				return true
			}
		}
	}
	return false
}

func jobDefinedIn(idx *snapshot.Index, fileKey, job string) bool {
	f := idx.ByKey[fileKey]
	if f == nil {
		return false
	}
	for _, j := range f.Jobs {
		if j.Name == job {
			return true
		}
	}
	return false
}

func findJobLink(idx *snapshot.Index, fileKey, job string) *jobLink {
	f := idx.ByKey[fileKey]
	if f == nil {
		return nil
	}
	link := &jobLink{}
	for _, j := range f.Jobs {
		for _, e := range j.Extends {
			if e == job {
				link.extends = true
			}
		}
		for _, r := range j.References {
			if strings.HasPrefix(r, job) {
				link.reference = true
			}
		}
	}
	if link.extends || link.reference {
		return link
	}
	return nil
}

func escapeMermaid(s string) string {
	s = strings.ReplaceAll(s, `"`, `'`)
	s = strings.ReplaceAll(s, "\n", " ")
	return s
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}

// CountUnresolvedIncludes returns how many edges still have unresolved $vars / $[[ inputs ]].
func CountUnresolvedIncludes(snap *snapshot.Snapshot) int {
	if snap == nil {
		return 0
	}
	n := 0
	for _, e := range snap.Edges {
		if len(e.Unresolved) > 0 {
			n++
			continue
		}
		if strings.Contains(e.ToPath, "$") || strings.Contains(e.ToProject, "$") || strings.Contains(e.ToRef, "$") ||
			strings.Contains(e.Component, "$") || strings.Contains(e.RemoteURL, "$") {
			n++
		}
	}
	return n
}

// UnresolvedWarning is the shared warning text for impact / who-uses / report.
func UnresolvedWarning(n int) string {
	if n <= 0 {
		return ""
	}
	return fmt.Sprintf("%d unresolved include(s) may hide consumers — re-scan with --var/--vars-file and/or --expand-project-vars", n)
}
