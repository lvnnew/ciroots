package impact

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/lvnnew/ciroots/internal/gitlab"
	"github.com/lvnnew/ciroots/internal/query"
	"github.com/lvnnew/ciroots/internal/snapshot"
)

type Options struct {
	Project      string
	Base         string
	Head         string
	ChangedFiles []string
	Lint         bool
	Client       *gitlab.Client
}

type Result struct {
	Project       string       `json:"project"`
	Base          string       `json:"base,omitempty"`
	Head          string       `json:"head,omitempty"`
	ChangedFiles  []string     `json:"changed_files"`
	Affected      []Affected   `json:"affected"`
	Moving        int          `json:"moving_count"`
	Pinned        int          `json:"pinned_count"`
	Local         int          `json:"local_count"` // neither pinned nor moving (local / n/a)
	Partial       bool         `json:"partial,omitempty"`
	PartialReason string       `json:"partial_reason,omitempty"`
	LintResults   []LintResult `json:"lint_results,omitempty"`
}

type Affected struct {
	ConsumerProject string   `json:"consumer_project"`
	ConsumerFile    string   `json:"consumer_file"`
	TemplatePath    string   `json:"template_path"`
	TemplateRef     string   `json:"template_ref,omitempty"`
	RefKind         string   `json:"ref_kind,omitempty"`
	Pinned          bool     `json:"pinned"`
	Moving          bool     `json:"moving"`
	Jobs            []string `json:"jobs,omitempty"`
	Chain           []string `json:"chain,omitempty"`
}

type LintResult struct {
	Project string   `json:"project"`
	Valid   bool     `json:"valid"`
	Errors  []string `json:"errors,omitempty"`
}

func Analyze(ctx context.Context, snap *snapshot.Snapshot, opts Options) (*Result, error) {
	changed := append([]string{}, opts.ChangedFiles...)
	if len(changed) == 0 {
		if opts.Client == nil {
			return nil, fmt.Errorf("provide --files or --base/--head with API access")
		}
		if opts.Base == "" || opts.Head == "" {
			return nil, fmt.Errorf("provide --base and --head (or --files)")
		}
		paths, err := opts.Client.Compare(ctx, opts.Project, opts.Base, opts.Head)
		if err != nil {
			return nil, fmt.Errorf("compare refs: %w", err)
		}
		changed = paths
	}

	res := &Result{
		Project:       opts.Project,
		Base:          opts.Base,
		Head:          opts.Head,
		ChangedFiles:  changed,
		Partial:       snap.Meta.Partial,
		PartialReason: snap.Meta.PartialReason,
	}

	seen := map[string]struct{}{}
	for _, path := range changed {
		usages, err := query.WhoUses(snap, opts.Project+":"+path)
		if err != nil {
			continue
		}
		for _, u := range usages {
			// One row per consumer+file+template+ref (same template at main and v1.2.0 are distinct).
			key := u.ConsumerProject + "|" + u.ConsumerFile + "|" + path + "|" + u.ToRef + "|" + u.Job
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			a := Affected{
				ConsumerProject: u.ConsumerProject,
				ConsumerFile:    u.ConsumerFile,
				TemplatePath:    path,
				TemplateRef:     u.ToRef,
				RefKind:         u.RefKind,
				Pinned:          u.Pinned,
				Moving:          u.Moving,
				Chain:           u.Chain,
			}
			if u.Job != "" {
				a.Jobs = []string{u.Job}
			}
			switch {
			case a.Pinned:
				res.Pinned++
			case a.Moving:
				res.Moving++
			default:
				res.Local++
			}
			res.Affected = append(res.Affected, a)
		}
	}

	sort.Slice(res.Affected, func(i, j int) bool {
		if res.Affected[i].ConsumerProject != res.Affected[j].ConsumerProject {
			return res.Affected[i].ConsumerProject < res.Affected[j].ConsumerProject
		}
		return res.Affected[i].TemplatePath < res.Affected[j].TemplatePath
	})

	if opts.Lint && opts.Client != nil {
		projects := map[string]struct{}{}
		for _, a := range res.Affected {
			projects[a.ConsumerProject] = struct{}{}
		}
		for p := range projects {
			// Lint requires content — fetch default CI config if possible
			proj, err := opts.Client.GetProject(ctx, p)
			if err != nil {
				res.LintResults = append(res.LintResults, LintResult{Project: p, Valid: false, Errors: []string{err.Error()}})
				continue
			}
			ciPath := proj.CIConfigPath
			if ciPath == "" {
				ciPath = ".gitlab-ci.yml"
			}
			content, _, err := opts.Client.FileContent(ctx, p, ciPath, proj.DefaultBranch)
			if err != nil {
				res.LintResults = append(res.LintResults, LintResult{Project: p, Valid: false, Errors: []string{err.Error()}})
				continue
			}
			valid, errs, err := opts.Client.LintCI(ctx, p, string(content), proj.DefaultBranch)
			if err != nil {
				res.LintResults = append(res.LintResults, LintResult{Project: p, Valid: false, Errors: []string{err.Error()}})
				continue
			}
			res.LintResults = append(res.LintResults, LintResult{Project: p, Valid: valid, Errors: errs})
		}
	}

	return res, nil
}

// Markdown renders an MR-comment friendly summary.
func Markdown(r *Result) string {
	var b strings.Builder
	b.WriteString("## ciroots impact\n\n")
	fmt.Fprintf(&b, "Template project **`%s`**", r.Project)
	if r.Base != "" && r.Head != "" {
		fmt.Fprintf(&b, " (`%s`…`%s`)", r.Base, r.Head)
	}
	b.WriteString("\n\n")
	if r.Partial {
		fmt.Fprintf(&b, "> Partial snapshot (%s) — impact may be incomplete.\n\n", r.PartialReason)
	}
	fmt.Fprintf(&b, "Changed files: **%d** · Affected: **%d** · Moving: **%d** · Pinned: **%d** · Local: **%d**\n\n",
		len(r.ChangedFiles), len(r.Affected), r.Moving, r.Pinned, r.Local)

	if len(r.ChangedFiles) > 0 {
		b.WriteString("### Changed files\n\n")
		for _, f := range r.ChangedFiles {
			fmt.Fprintf(&b, "- `%s`\n", f)
		}
		b.WriteString("\n")
	}

	if len(r.Affected) == 0 {
		b.WriteString("No consumer projects in the snapshot include these files.\n")
		return b.String()
	}

	b.WriteString("### Affected consumers\n\n")
	b.WriteString("| Consumer | File | Template | Ref | Pin |\n| --- | --- | --- | --- | --- |\n")
	for _, a := range r.Affected {
		fmt.Fprintf(&b, "| `%s` | `%s` | `%s` | `%s` | %s |\n",
			a.ConsumerProject, a.ConsumerFile, a.TemplatePath, a.TemplateRef, pinLabel(a.Pinned, a.Moving, a.RefKind, ""))
	}

	if len(r.LintResults) > 0 {
		b.WriteString("\n### CI lint\n\n")
		for _, l := range r.LintResults {
			status := "✅ valid"
			if !l.Valid {
				status = "❌ invalid"
			}
			fmt.Fprintf(&b, "- `%s`: %s\n", l.Project, status)
			for _, e := range l.Errors {
				fmt.Fprintf(&b, "  - %s\n", e)
			}
		}
	}

	b.WriteString("\n---\n*Generated by [ciroots](https://github.com/lvnnew/ciroots). Not affiliated with GitLab.*\n")
	return b.String()
}

func pinLabel(pinned, moving bool, refKind, edgeKind string) string {
	if pinned {
		return "pinned"
	}
	if moving {
		return "moving"
	}
	if edgeKind == "local" || refKind == "n/a" || refKind == "" {
		return "local"
	}
	if edgeKind == "template" || refKind == "template" {
		return "template"
	}
	return refKind
}

// ExampleJob is a sample .gitlab-ci.yml job that posts impact on MRs.
func ExampleJob() string {
	return `# .gitlab-ci.yml — post ciroots impact on template MRs
ciroots-impact:
  stage: test
  image: golang:1.24
  rules:
    - if: $CI_PIPELINE_SOURCE == "merge_request_event"
  variables:
    CIROOTS_TOKEN: $CIROOTS_TOKEN   # read_api
    CIROOTS_URL: $CI_SERVER_URL
  script:
    - go install github.com/lvnnew/ciroots/cmd/ciroots@latest
    - ciroots scan --group "$CI_PROJECT_ROOT_NAMESPACE" -o snapshot.json
    - |
      ciroots impact --snapshot snapshot.json \
        --project "$CI_PROJECT_PATH" \
        --base "$CI_MERGE_REQUEST_DIFF_BASE_SHA" \
        --head "$CI_COMMIT_SHA" \
        --format markdown > impact.md
    - |
      if command -v glab >/dev/null; then
        glab mr note -m "$(cat impact.md)"
      else
        cat impact.md
      fi
`
}
