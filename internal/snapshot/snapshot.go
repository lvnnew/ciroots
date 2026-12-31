package snapshot

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"
)

const SchemaVersion = "1"

// Snapshot is an offline graph of GitLab CI includes across projects.
// Variable values and secrets from CI files are never stored.
type Snapshot struct {
	Version  string    `json:"version"`
	Meta     Meta      `json:"meta"`
	Projects []Project `json:"projects"`
	Files    []File    `json:"files"`
	Edges    []Edge    `json:"edges"`
	Warnings []string  `json:"warnings,omitempty"`
}

type Meta struct {
	Source        string    `json:"source"` // gitlab|local|demo
	BaseURL       string    `json:"base_url,omitempty"`
	GroupPath     string    `json:"group_path,omitempty"`
	CapturedAt    time.Time `json:"captured_at"`
	ToolVersion   string    `json:"tool_version,omitempty"`
	ProjectN      int       `json:"project_count"`
	FileN         int       `json:"file_count"`
	EdgeN         int       `json:"edge_count"`
	Partial       bool      `json:"partial,omitempty"` // interrupted or timed out
	PartialReason string    `json:"partial_reason,omitempty"`
}

type Project struct {
	ID            int64  `json:"id,omitempty"`
	Path          string `json:"path"` // namespace/project
	Name          string `json:"name,omitempty"`
	DefaultBranch string `json:"default_branch,omitempty"`
	CIConfigPath  string `json:"ci_config_path,omitempty"`
	Archived      bool   `json:"archived,omitempty"`
	WebURL        string `json:"web_url,omitempty"`
	Description   string `json:"description,omitempty"`
}

// File is a CI YAML file discovered during scan (sanitized — no secret values).
type File struct {
	Key           string   `json:"key"` // project@ref:path
	ProjectPath   string   `json:"project"`
	Path          string   `json:"path"`
	Ref           string   `json:"ref"`
	RefKind       string   `json:"ref_kind,omitempty"` // branch|tag|sha|unknown
	SHA           string   `json:"sha,omitempty"`
	Jobs          []Job    `json:"jobs,omitempty"`
	Stages        []string `json:"stages,omitempty"`
	HasSpec       bool     `json:"has_spec,omitempty"`
	InputKeys     []string `json:"input_keys,omitempty"` // keys only, never values
	Broken        bool     `json:"broken,omitempty"`
	InvalidConfig bool     `json:"invalid_config,omitempty"` // e.g. >2 YAML documents (GitLab rejects)
	NoCI          bool     `json:"no_ci,omitempty"`          // project has no CI config (not an error)
	Forbidden     bool     `json:"forbidden,omitempty"`      // 403 / no access
	External      bool     `json:"external,omitempty"`       // recorded but not fetched (e.g. template offline)
	NotScanned    bool     `json:"not_scanned,omitempty"`    // cut off by timeout/interrupt/rate limit
	Error         string   `json:"error,omitempty"`
}

type Job struct {
	Name       string   `json:"name"`
	Hidden     bool     `json:"hidden,omitempty"`
	Stage      string   `json:"stage,omitempty"`
	Extends    []string `json:"extends,omitempty"`
	References []string `json:"references,omitempty"` // !reference targets as job[/key...]
	Trigger    bool     `json:"trigger,omitempty"`
}

// Edge is a resolved include (or recorded remote / broken include).
type Edge struct {
	ID          string            `json:"id"`
	FromKey     string            `json:"from"` // File.Key
	ToKey       string            `json:"to,omitempty"`
	Kind        string            `json:"kind"` // local|project|template|component|remote|trigger
	FromProject string            `json:"from_project"`
	FromPath    string            `json:"from_path"`
	FromRef     string            `json:"from_ref,omitempty"`
	ToProject   string            `json:"to_project,omitempty"`
	ToPath      string            `json:"to_path,omitempty"`
	ToRef       string            `json:"to_ref,omitempty"`
	RefKind     string            `json:"ref_kind,omitempty"` // branch|tag|sha|unresolved|n/a
	Pinned      bool              `json:"pinned,omitempty"`   // tag or sha
	Moving      bool              `json:"moving,omitempty"`   // branch or empty→default
	RemoteURL   string            `json:"remote_url,omitempty"`
	Component   string            `json:"component,omitempty"`
	InputKeys   []string          `json:"input_keys,omitempty"`
	Rules       string            `json:"rules,omitempty"` // summary, not evaluated CI vars
	Conditional bool              `json:"conditional,omitempty"`
	Unresolved  []string          `json:"unresolved,omitempty"`
	Broken      bool              `json:"broken,omitempty"`
	Error       string            `json:"error,omitempty"`
	Depth       int               `json:"depth,omitempty"`
	ConsumerJob string            `json:"consumer_job,omitempty"` // for trigger:include
	Extra       map[string]string `json:"extra,omitempty"`
}

// FileKey builds the canonical file identity. Paths are normalized (no leading /).
func FileKey(project, ref, path string) string {
	project = strings.Trim(project, "/")
	path = strings.TrimPrefix(strings.ReplaceAll(path, "\\", "/"), "/")
	for strings.HasPrefix(path, "./") {
		path = strings.TrimPrefix(path, "./")
	}
	if ref == "" {
		ref = "HEAD"
	}
	return project + "@" + ref + ":" + path
}

// ParseFileKey splits project@ref:path.
func ParseFileKey(key string) (project, ref, path string, ok bool) {
	at := strings.Index(key, "@")
	if at < 0 {
		return "", "", "", false
	}
	rest := key[at+1:]
	colon := strings.Index(rest, ":")
	if colon < 0 {
		return "", "", "", false
	}
	return key[:at], rest[:colon], rest[colon+1:], true
}

func (s *Snapshot) Validate() error {
	if s == nil {
		return fmt.Errorf("snapshot is nil")
	}
	if s.Version != SchemaVersion {
		return fmt.Errorf("unsupported snapshot version %q, want %q", s.Version, SchemaVersion)
	}
	return nil
}

func (s *Snapshot) Index() *Index {
	idx := &Index{
		Snap:     s,
		ByPath:   map[string]*Project{},
		ByKey:    map[string]*File{},
		OutEdges: map[string][]*Edge{},
		InEdges:  map[string][]*Edge{},
	}
	for i := range s.Projects {
		p := &s.Projects[i]
		idx.ByPath[p.Path] = p
	}
	for i := range s.Files {
		f := &s.Files[i]
		idx.ByKey[f.Key] = f
	}
	for i := range s.Edges {
		e := &s.Edges[i]
		idx.OutEdges[e.FromKey] = append(idx.OutEdges[e.FromKey], e)
		if e.ToKey != "" {
			idx.InEdges[e.ToKey] = append(idx.InEdges[e.ToKey], e)
		}
	}
	return idx
}

type Index struct {
	Snap     *Snapshot
	ByPath   map[string]*Project
	ByKey    map[string]*File
	OutEdges map[string][]*Edge
	InEdges  map[string][]*Edge
}

func (s *Snapshot) Finalize() {
	s.Meta.ProjectN = len(s.Projects)
	s.Meta.FileN = len(s.Files)
	s.Meta.EdgeN = len(s.Edges)
	sort.Slice(s.Projects, func(i, j int) bool { return s.Projects[i].Path < s.Projects[j].Path })
	sort.Slice(s.Files, func(i, j int) bool { return s.Files[i].Key < s.Files[j].Key })
	sort.Slice(s.Edges, func(i, j int) bool { return s.Edges[i].ID < s.Edges[j].ID })
}

func Load(path string) (*Snapshot, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var s Snapshot
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, err
	}
	if err := s.Validate(); err != nil {
		return nil, err
	}
	return &s, nil
}

func (s *Snapshot) Save(path string) error {
	if err := s.Validate(); err != nil {
		return err
	}
	s.Finalize()
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// ProjectFiles returns files belonging to a project path (any ref).
func (idx *Index) ProjectFiles(project string) []*File {
	var out []*File
	for _, f := range idx.ByKey {
		if f.ProjectPath == project {
			out = append(out, f)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}
