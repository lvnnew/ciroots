package impact

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/lvnnew/ciroots/internal/gitlab"
	"github.com/lvnnew/ciroots/internal/query"
	"github.com/lvnnew/ciroots/internal/snapshot"
	"github.com/lvnnew/ciroots/internal/version"
)

type Options struct {
	Project      string
	Base         string
	Head         string
	ChangedFiles []string
	Client       *gitlab.Client
}

type Result struct {
	Project            string     `json:"project"`
	Base               string     `json:"base,omitempty"`
	Head               string     `json:"head,omitempty"`
	ChangedFiles       []string   `json:"changed_files"`
	Affected           []Affected `json:"affected"`
	Moving             int        `json:"moving_count"`
	Pinned             int        `json:"pinned_count"`
	Local              int        `json:"local_count"` // neither pinned nor moving (local / n/a)
	Partial            bool       `json:"partial,omitempty"`
	PartialReason      string     `json:"partial_reason,omitempty"`
	UnresolvedIncludes int        `json:"unresolved_includes,omitempty"`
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
		Project:            opts.Project,
		Base:               opts.Base,
		Head:               opts.Head,
		ChangedFiles:       changed,
		Partial:            snap.Meta.Partial,
		PartialReason:      snap.Meta.PartialReason,
		UnresolvedIncludes: query.CountUnresolvedIncludes(snap),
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
	if r.UnresolvedIncludes > 0 {
		fmt.Fprintf(&b, "> **%d** unresolved include(s) in the snapshot may hide consumers. Pass `--var` / `--vars-file` or `--expand-project-vars` on scan.\n\n", r.UnresolvedIncludes)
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

// NoteMarker tags the MR note that `impact --comment-mr` creates and later updates.
const NoteMarker = "<!-- ciroots-impact -->"

// NoteBody is the MR note posted by `impact --comment-mr`.
func NoteBody(r *Result) string {
	return NoteMarker + "\n" + Markdown(r)
}

// ExamplePinVersion returns a published release pin from the running binary, or "".
func ExamplePinVersion() string {
	return version.Pin()
}

// ExampleJob is a sample .gitlab-ci.yml that posts impact on template MRs.
// Release builds (goreleaser ldflags) pin their own version. Snapshots / git-describe /
// -dev builds resolve GitHub releases/latest at job runtime (or use --pin-version).
func ExampleJob() string {
	if pin := ExamplePinVersion(); pin != "" {
		return ExampleJobWithPin(pin)
	}
	return exampleJobYAML("", true)
}

// ExampleJobWithPin pins CIROOTS_VERSION explicitly (semver without leading "v").
func ExampleJobWithPin(pin string) string {
	pin = version.ReleasePin(pin)
	if pin == "" {
		return exampleJobYAML("", true)
	}
	return exampleJobYAML(pin, false)
}

func exampleJobYAML(pin string, resolveLatest bool) string {
	versionNote := "CIROOTS_VERSION is pinned from this release binary (" + pin + ")."
	versionBlock := `    CIROOTS_VERSION: "` + pin + `"
    CIROOTS_URL: $CI_SERVER_URL
    CIROOTS_DOWNLOAD_BASE: "https://github.com/lvnnew/ciroots/releases/download/v${CIROOTS_VERSION}"`
	resolveBlock := ""
	if resolveLatest {
		versionNote = "This binary is not a published release (snapshot/git-describe/dev). " +
			"The job resolves GitHub releases/latest at runtime; override with --pin-version."
		versionBlock = `    CIROOTS_URL: $CI_SERVER_URL
    CIROOTS_RELEASES_LATEST: "https://github.com/lvnnew/ciroots/releases/latest"`
		resolveBlock = `
      # Resolve latest published release (tag without leading v).
      TAG_URL=$(curl -fsSL -o /dev/null -w '%{url_effective}' "$CIROOTS_RELEASES_LATEST")
      TAG=${TAG_URL##*/}
      CIROOTS_VERSION=${TAG#v}
      test -n "$CIROOTS_VERSION" || { echo "ciroots: failed to resolve latest release from $CIROOTS_RELEASES_LATEST" >&2; exit 1; }
      CIROOTS_DOWNLOAD_BASE="https://github.com/lvnnew/ciroots/releases/download/v${CIROOTS_VERSION}"
      echo "ciroots: using latest release v${CIROOTS_VERSION}"
`
	}
	return `# .gitlab-ci.yml of the templates project
#
# CI/CD variables (masked; CIROOTS_TOKEN must not be "Protected", otherwise
# merge request pipelines from unprotected branches cannot read it):
#   CIROOTS_TOKEN          api scope, needed to write the MR note
#   CIROOTS_SCAN_TOKEN     optional read_api token for the scan job
#   CIROOTS_DOWNLOAD_BASE  optional; default GitHub releases URL (override to serve a local build)
# The scan token must be able to read every consumer project.
# Jobs use stage: test. GitLab skips pipelines whose only jobs are in .pre/.post,
# so a snapshot-only schedule or an impact-only MR would never be created.
# If this project defines a custom stages list, change stage: test to one of those stages.
# ` + versionNote + `

.ciroots:
  image:
    name: alpine:3.21
  stage: test
  variables:
` + versionBlock + `
  before_script:
    - apk add --no-cache curl ca-certificates
    - |
      set -e
      case "$(uname -m)" in
        x86_64|amd64) ARCH=amd64 ;;
        aarch64|arm64) ARCH=arm64 ;;
        *) echo "ciroots: unsupported arch $(uname -m) (need amd64 or arm64)" >&2; exit 1 ;;
      esac
` + resolveBlock + `      ARCHIVE="ciroots_${CIROOTS_VERSION}_linux_${ARCH}.tar.gz"
      SUMS="ciroots_${CIROOTS_VERSION}_checksums.txt"
      curl -fsSL "${CIROOTS_DOWNLOAD_BASE}/${ARCHIVE}" -o "/tmp/${ARCHIVE}" \
        || { echo "ciroots: download failed ${CIROOTS_DOWNLOAD_BASE}/${ARCHIVE}" >&2; exit 1; }
      curl -fsSL "${CIROOTS_DOWNLOAD_BASE}/${SUMS}" -o "/tmp/${SUMS}" \
        || { echo "ciroots: checksums download failed ${CIROOTS_DOWNLOAD_BASE}/${SUMS}" >&2; exit 1; }
      # Match the exact archive name as a full line (checksums also list *.tar.gz.sbom.json).
      (cd /tmp && grep -E "  ${ARCHIVE}$" "${SUMS}" | sha256sum -c -) \
        || { echo "ciroots: checksum mismatch for ${ARCHIVE}" >&2; exit 1; }
      mkdir -p /usr/local/bin
      tar xz -C /usr/local/bin -f "/tmp/${ARCHIVE}" ciroots
      chmod +x /usr/local/bin/ciroots
      command -v ciroots >/dev/null || { echo "ciroots: binary not on PATH after install" >&2; exit 1; }
      ciroots version

# Scans on default-branch pipelines, including pipeline schedules (add one to
# keep the snapshot fresh). Artifacts last 30 days.
ciroots-snapshot:
  extends: .ciroots
  rules:
    - if: $CI_COMMIT_BRANCH == $CI_DEFAULT_BRANCH
  script:
    - ciroots scan --group "$CI_PROJECT_ROOT_NAMESPACE" --token "${CIROOTS_SCAN_TOKEN:-$CIROOTS_TOKEN}" -o snapshot.json
  artifacts:
    paths: [snapshot.json]
    expire_in: 30 days

# Prefers the scheduled/default-branch snapshot; falls back to a fresh scan.
ciroots-impact:
  extends: .ciroots
  rules:
    - if: $CI_PIPELINE_SOURCE == "merge_request_event"
  script:
    - |
      set -e
      if curl -fsSL --header "JOB-TOKEN: $CI_JOB_TOKEN" -o snapshot.json \
        "$CI_API_V4_URL/projects/$CI_PROJECT_ID/jobs/artifacts/$CI_DEFAULT_BRANCH/raw/snapshot.json?job=ciroots-snapshot"
      then
        echo "using snapshot artifact from $CI_DEFAULT_BRANCH"
      else
        echo "snapshot artifact missing/expired — scanning now" >&2
        ciroots scan --group "$CI_PROJECT_ROOT_NAMESPACE" --token "${CIROOTS_SCAN_TOKEN:-$CIROOTS_TOKEN}" -o snapshot.json
      fi
    - |
      ciroots impact -s snapshot.json \
        --project "$CI_PROJECT_PATH" \
        --base "$CI_MERGE_REQUEST_DIFF_BASE_SHA" \
        --head "$CI_COMMIT_SHA" \
        --comment-mr "$CI_MERGE_REQUEST_IID"
`
}
