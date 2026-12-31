package resolve

import (
	"fmt"
	"io"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// Known top-level CI keys that are not jobs.
var reservedTop = map[string]struct{}{
	"image": {}, "services": {}, "stages": {}, "types": {}, "before_script": {},
	"after_script": {}, "variables": {}, "cache": {}, "include": {}, "pages": {},
	"workflow": {}, "default": {}, "spec": {},
}

// ParsedCI is a sanitized view of a CI YAML document (all YAML documents in the file).
type ParsedCI struct {
	Stages           []string
	Jobs             []ParsedJob
	Includes         []Include
	InputKeys        []string
	InputDefaults    map[string]string // spec.inputs.*.default (stringified); never secrets from variables:
	HasSpec          bool
	DocCount         int
	InvalidConfig    bool   // e.g. too many YAML documents (GitLab rejects 3+)
	InvalidReason    string // human-readable
	RawHints         []string
	UnknownFunctions []string // $[[ inputs.x | unknown ]] names (for warnings)
}

type ParsedJob struct {
	Name       string
	Hidden     bool
	Stage      string
	Extends    []string
	References []string
	Trigger    *Trigger
}

type Trigger struct {
	Include []Include
	Project string
	Branch  string
}

type Include struct {
	Kind      string // local|project|template|component|remote|artifact
	Local     string
	Project   string
	File      []string
	Ref       string
	Template  string
	Component string
	Remote    string
	Inputs    map[string]string // values may contain $vars; we keep for expansion of known only
	Rules     bool
	Raw       string
}

var (
	varPattern = regexp.MustCompile(`\$\{?([A-Za-z_][A-Za-z0-9_]*)\}?`)
	// inputs.name with optional | function | function… (GitLab max 3 functions).
	inputPattern = regexp.MustCompile(`\$\[\[\s*inputs\.([A-Za-z0-9_-]+)((?:\s*\|\s*[^|\]]+)*)\s*\]\]`)
	referenceTag = regexp.MustCompile(`!reference\s*\[([^\]]+)\]`)
)

// MaxCIYAMLDocuments is GitLab's limit (spec header + body). More documents are invalid.
const MaxCIYAMLDocuments = 2

// ParseCIYAML parses CI YAML (all documents), tolerating !reference and anchors.
// GitLab component / spec files use `spec:` then `---` then the body; both are read.
func ParseCIYAML(data []byte) (*ParsedCI, error) {
	text := sanitizeForParse(string(data))
	out, err := parseCIYAMLDocs(text)
	if err != nil {
		text2 := stripYAMLTags(text)
		out, err = parseCIYAMLDocs(text2)
		if err != nil {
			return nil, fmt.Errorf("parse CI YAML: %w", err)
		}
	}
	out.RawHints = collectVars(text)
	return out, nil
}

func parseCIYAMLDocs(text string) (*ParsedCI, error) {
	out := &ParsedCI{InputDefaults: map[string]string{}}
	dec := yaml.NewDecoder(strings.NewReader(text))
	for {
		var root yaml.Node
		err := dec.Decode(&root)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		out.DocCount++
		doc := &root
		if root.Kind == yaml.DocumentNode && len(root.Content) > 0 {
			doc = root.Content[0]
		}
		if doc.Kind != yaml.MappingNode {
			continue
		}
		mergeCIDoc(out, doc)
	}
	if out.DocCount > MaxCIYAMLDocuments {
		out.InvalidConfig = true
		out.InvalidReason = fmt.Sprintf("CI YAML has %d documents (GitLab allows at most %d: spec header + body)", out.DocCount, MaxCIYAMLDocuments)
		// Do not expose includes/jobs from an invalid config — matches GitLab rejection.
		out.Includes = nil
		out.Jobs = nil
		out.Stages = nil
	}
	return out, nil
}

func mergeCIDoc(out *ParsedCI, doc *yaml.Node) {
	for i := 0; i+1 < len(doc.Content); i += 2 {
		k := doc.Content[i].Value
		v := doc.Content[i+1]
		switch k {
		case "stages", "types":
			out.Stages = append(out.Stages, stringSeq(v)...)
		case "include":
			out.Includes = append(out.Includes, parseIncludes(v)...)
		case "spec":
			out.HasSpec = true
			keys, defaults := parseSpecInputs(v)
			out.InputKeys = append(out.InputKeys, keys...)
			for dk, dv := range defaults {
				if _, exists := out.InputDefaults[dk]; !exists {
					out.InputDefaults[dk] = dv
				}
			}
		case "variables":
			// Intentionally ignore values — never store secrets.
			continue
		default:
			if _, reserved := reservedTop[k]; reserved {
				continue
			}
			if v.Kind != yaml.MappingNode && v.Kind != yaml.ScalarNode {
				continue
			}
			out.Jobs = append(out.Jobs, parseJob(k, v))
		}
	}
}

func sanitizeForParse(s string) string {
	// Convert !reference [a, b] into a plain string marker so yaml.v3 accepts it.
	s = referenceTag.ReplaceAllStringFunc(s, func(m string) string {
		inner := referenceTag.FindStringSubmatch(m)
		if len(inner) < 2 {
			return `"__ref__"`
		}
		parts := splitRefArgs(inner[1])
		return fmt.Sprintf("%q", "__reference__:"+strings.Join(parts, "/"))
	})
	return s
}

func stripYAMLTags(s string) string {
	re := regexp.MustCompile(`![A-Za-z_][\w-]*`)
	return re.ReplaceAllString(s, "")
}

func splitRefArgs(s string) []string {
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		p = strings.Trim(p, `"'`)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func parseJob(name string, n *yaml.Node) ParsedJob {
	j := ParsedJob{
		Name:   name,
		Hidden: strings.HasPrefix(name, "."),
	}
	if n.Kind != yaml.MappingNode {
		return j
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k := n.Content[i].Value
		v := n.Content[i+1]
		switch k {
		case "stage":
			j.Stage = scalar(v)
		case "extends":
			j.Extends = stringOrSeq(v)
		case "trigger":
			j.Trigger = parseTrigger(v)
		}
		// Collect !reference markers embedded as scalars
		collectRefs(v, &j.References)
	}
	return j
}

func collectRefs(n *yaml.Node, out *[]string) {
	if n == nil {
		return
	}
	if n.Kind == yaml.ScalarNode && strings.HasPrefix(n.Value, "__reference__:") {
		*out = appendUnique(*out, strings.TrimPrefix(n.Value, "__reference__:"))
	}
	for _, c := range n.Content {
		collectRefs(c, out)
	}
}

func parseTrigger(n *yaml.Node) *Trigger {
	t := &Trigger{}
	if n.Kind == yaml.ScalarNode {
		return t
	}
	if n.Kind != yaml.MappingNode {
		return t
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k := n.Content[i].Value
		v := n.Content[i+1]
		switch k {
		case "include":
			t.Include = parseIncludes(v)
		case "project":
			t.Project = scalar(v)
		case "branch":
			t.Branch = scalar(v)
		}
	}
	return t
}

func parseIncludes(n *yaml.Node) []Include {
	var out []Include
	switch n.Kind {
	case yaml.ScalarNode:
		out = append(out, Include{Kind: "local", Local: n.Value, Raw: n.Value})
	case yaml.SequenceNode:
		for _, item := range n.Content {
			out = append(out, parseIncludeItem(item)...)
		}
	case yaml.MappingNode:
		out = append(out, parseIncludeItem(n)...)
	}
	return out
}

func parseIncludeItem(n *yaml.Node) []Include {
	if n.Kind == yaml.ScalarNode {
		return []Include{{Kind: "local", Local: n.Value, Raw: n.Value}}
	}
	if n.Kind != yaml.MappingNode {
		return nil
	}
	inc := Include{Inputs: map[string]string{}}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k := n.Content[i].Value
		v := n.Content[i+1]
		switch k {
		case "local":
			inc.Kind = "local"
			inc.Local = scalar(v)
		case "project":
			inc.Kind = "project"
			inc.Project = scalar(v)
		case "file":
			inc.File = stringOrSeq(v)
		case "ref":
			inc.Ref = scalar(v)
		case "template":
			inc.Kind = "template"
			inc.Template = scalar(v)
		case "component":
			inc.Kind = "component"
			inc.Component = scalar(v)
		case "remote":
			inc.Kind = "remote"
			inc.Remote = scalar(v)
		case "inputs":
			if v.Kind == yaml.MappingNode {
				for j := 0; j+1 < len(v.Content); j += 2 {
					inc.Inputs[v.Content[j].Value] = scalar(v.Content[j+1])
				}
			}
		case "rules":
			inc.Rules = true
		}
	}
	if inc.Kind == "" {
		if inc.Local != "" {
			inc.Kind = "local"
		} else if inc.Template != "" {
			inc.Kind = "template"
		} else if inc.Component != "" {
			inc.Kind = "component"
		} else if inc.Remote != "" {
			inc.Kind = "remote"
		} else if inc.Project != "" {
			inc.Kind = "project"
		}
	}
	// project include with multiple files → one Include per file
	if inc.Kind == "project" && len(inc.File) > 1 {
		var many []Include
		for _, f := range inc.File {
			cp := inc
			cp.File = []string{f}
			many = append(many, cp)
		}
		return many
	}
	return []Include{inc}
}

// parseSpecInputs returns input keys and string defaults from `spec: inputs:`.
func parseSpecInputs(n *yaml.Node) (keys []string, defaults map[string]string) {
	defaults = map[string]string{}
	if n.Kind != yaml.MappingNode {
		return nil, defaults
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value != "inputs" {
			continue
		}
		inputs := n.Content[i+1]
		if inputs.Kind != yaml.MappingNode {
			return nil, defaults
		}
		for j := 0; j+1 < len(inputs.Content); j += 2 {
			name := inputs.Content[j].Value
			keys = append(keys, name)
			def := specInputDefault(inputs.Content[j+1])
			if def != "" {
				defaults[name] = def
			}
		}
		return keys, defaults
	}
	return nil, defaults
}

func specInputDefault(n *yaml.Node) string {
	if n == nil {
		return ""
	}
	switch n.Kind {
	case yaml.ScalarNode:
		return n.Value
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			if n.Content[i].Value == "default" {
				return scalar(n.Content[i+1])
			}
		}
	}
	return ""
}

func scalar(n *yaml.Node) string {
	if n == nil {
		return ""
	}
	return n.Value
}

func stringSeq(n *yaml.Node) []string {
	if n == nil {
		return nil
	}
	if n.Kind == yaml.ScalarNode {
		return []string{n.Value}
	}
	var out []string
	for _, c := range n.Content {
		if c.Kind == yaml.ScalarNode {
			out = append(out, c.Value)
		}
	}
	return out
}

func stringOrSeq(n *yaml.Node) []string {
	return stringSeq(n)
}

func collectVars(text string) []string {
	seen := map[string]struct{}{}
	var out []string
	for _, m := range varPattern.FindAllStringSubmatch(text, -1) {
		name := m[1]
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	return out
}

func appendUnique(ss []string, s string) []string {
	for _, x := range ss {
		if x == s {
			return ss
		}
	}
	return append(ss, s)
}

// ExpandKnown replaces $VAR / ${VAR} when present in known; returns unresolved names.
// Does not expand YAML `variables:` — GitLab also does not use same-file YAML variables
// for include path expansion the way project/predefined CI variables work.
func ExpandKnown(s string, known map[string]string) (expanded string, unresolved []string) {
	unresolved = []string{}
	expanded = varPattern.ReplaceAllStringFunc(s, func(m string) string {
		sub := varPattern.FindStringSubmatch(m)
		if len(sub) < 2 {
			return m
		}
		name := sub[1]
		if v, ok := known[name]; ok {
			return v
		}
		unresolved = appendUnique(unresolved, name)
		return m
	})
	return expanded, unresolved
}

// ExpandInputsResult holds expansion output and diagnostics.
type ExpandInputsResult struct {
	Expanded         string
	Unresolved       []string
	UnknownFunctions []string
}

// ExpandInputs replaces $[[ inputs.name | fn… ]] using inputs + optional known vars for expand_vars.
func ExpandInputs(s string, inputs map[string]string) (expanded string, unresolved []string) {
	r := ExpandInputsWith(s, inputs, nil)
	return r.Expanded, r.Unresolved
}

// ExpandInputsWith applies GitLab input interpolation functions (expand_vars, truncate, posix_escape, slugify).
func ExpandInputsWith(s string, inputs, known map[string]string) ExpandInputsResult {
	res := ExpandInputsResult{Unresolved: []string{}, UnknownFunctions: []string{}}
	if inputs == nil {
		inputs = map[string]string{}
	}
	res.Expanded = inputPattern.ReplaceAllStringFunc(s, func(m string) string {
		sub := inputPattern.FindStringSubmatch(m)
		if len(sub) < 2 {
			return m
		}
		name := sub[1]
		v, ok := inputs[name]
		if !ok {
			res.Unresolved = appendUnique(res.Unresolved, "inputs."+name)
			return m
		}
		funcs := parseInputFuncs(sub[2])
		if len(funcs) > 3 {
			funcs = funcs[:3]
		}
		for _, fn := range funcs {
			nv, unknown := applyInputFunc(v, fn, known)
			if unknown != "" {
				res.UnknownFunctions = appendUnique(res.UnknownFunctions, unknown)
				continue
			}
			v = nv
		}
		return v
	})
	return res
}

func parseInputFuncs(pipeExpr string) []string {
	pipeExpr = strings.TrimSpace(pipeExpr)
	if pipeExpr == "" {
		return nil
	}
	parts := strings.Split(pipeExpr, "|")
	var out []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func applyInputFunc(v, fn string, known map[string]string) (string, string) {
	fn = strings.TrimSpace(fn)
	name, args := fn, ""
	if i := strings.Index(fn, "("); i >= 0 {
		name = strings.TrimSpace(fn[:i])
		args = strings.TrimSuffix(strings.TrimSpace(fn[i+1:]), ")")
	}
	switch name {
	case "expand_vars":
		expanded, _ := ExpandKnown(v, known)
		return expanded, ""
	case "truncate":
		return truncateInput(v, args), ""
	case "posix_escape", "posix_quote": // posix_quote alias some docs; GitLab name is posix_escape
		return posixEscape(v), ""
	case "slugify":
		return slugifyInput(v), ""
	default:
		return v, name
	}
}

func truncateInput(v, args string) string {
	parts := strings.Split(args, ",")
	if len(parts) != 2 {
		return v
	}
	offset := atoiSafe(strings.TrimSpace(parts[0]))
	length := atoiSafe(strings.TrimSpace(parts[1]))
	runes := []rune(v)
	if offset < 0 {
		offset = 0
	}
	if offset >= len(runes) {
		return ""
	}
	end := offset + length
	if length < 0 || end > len(runes) {
		end = len(runes)
	}
	return string(runes[offset:end])
}

func atoiSafe(s string) int {
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int(c-'0')
	}
	return n
}

func posixEscape(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '|', '&', ';', '<', '>', '(', ')', '$', '`', '\\', '"', '\'', ' ', '\t', '\n', '*', '?', '[', ']', '#', '~', '=', '%':
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func slugifyInput(s string) string {
	s = strings.ToLower(s)
	var b strings.Builder
	prevDash := false
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			prevDash = false
		default:
			if !prevDash && b.Len() > 0 {
				b.WriteByte('-')
				prevDash = true
			}
		}
	}
	return strings.Trim(b.String(), "-")
}

// ExpandPath expands $[[ inputs.x | fn… ]] then $VAR / ${VAR}. Values from YAML `variables:` are never used.
func ExpandPath(s string, known map[string]string, inputs map[string]string) (expanded string, unresolved []string) {
	expanded, unresolved, _ = ExpandPathFull(s, known, known, inputs)
	return expanded, unresolved
}

// ExpandPathFull expands inputs (expand_vars uses expandVarsKnown) then residual $VAR with pathKnown.
// GitLab: expand_vars uses the including (pipeline) project's variables; other path $VARs use the file project.
func ExpandPathFull(s string, pathKnown, expandVarsKnown map[string]string, inputs map[string]string) (expanded string, unresolved, unknownFns []string) {
	if expandVarsKnown == nil {
		expandVarsKnown = pathKnown
	}
	r := ExpandInputsWith(s, inputs, expandVarsKnown)
	expanded, u2 := ExpandKnown(r.Expanded, pathKnown)
	return expanded, append(r.Unresolved, u2...), r.UnknownFunctions
}

// HasUnresolved reports whether s still contains $VAR or $[[ inputs.x ]] placeholders.
func HasUnresolved(s string) bool {
	return strings.Contains(s, "$")
}
