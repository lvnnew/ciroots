package cli

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/lvnnew/ciroots/internal/gitlab"
	"github.com/lvnnew/ciroots/internal/impact"
	"github.com/lvnnew/ciroots/internal/output"
)

func newImpactCmd() *cobra.Command {
	var (
		project    string
		mrProject  string
		base       string
		head       string
		files      []string
		commentMR  int
		example    bool
		pinVersion string
		baseURL    string
		token      string
	)
	cmd := &cobra.Command{
		Use:   "impact",
		Short: "Show which consumers are affected by template changes",
		Example: `  ciroots impact --project acme/ci-templates --base v1.2.0 --head HEAD -s snapshot.json
  ciroots impact --project acme/ci-templates --files templates/go.yml -s snapshot.json
  ciroots impact --project acme/ci-templates --base main --head HEAD -s snapshot.json --comment-mr 42
  ciroots impact --project acme/ci-templates --comment-mr 42 --mr-project 42 -s snapshot.json
  ciroots impact --example-job
  ciroots impact --example-job --pin-version 0.1.0`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if example {
				if pinVersion != "" {
					_, _ = fmt.Fprint(os.Stdout, impact.ExampleJobWithPin(pinVersion))
				} else {
					_, _ = fmt.Fprint(os.Stdout, impact.ExampleJob())
				}
				return nil
			}
			if project == "" {
				return fmt.Errorf("--project is required")
			}
			comment := cmd.Flags().Changed("comment-mr")
			if comment && commentMR <= 0 {
				return fmt.Errorf("--comment-mr needs a positive merge request IID")
			}
			snap, err := loadSnapshot()
			if err != nil {
				return err
			}
			if token == "" {
				token = os.Getenv("CIROOTS_TOKEN")
			}
			if comment && token == "" {
				return fmt.Errorf("--comment-mr needs --token or CIROOTS_TOKEN with api scope")
			}
			if baseURL == "" {
				baseURL = os.Getenv("CIROOTS_URL")
			}
			if baseURL == "" {
				baseURL = strings.TrimSuffix(os.Getenv("CI_API_V4_URL"), "/api/v4")
			}
			if baseURL == "" {
				baseURL = "https://gitlab.com"
			}
			var client *gitlab.Client
			// Compare works anonymously for public projects.
			if comment || (len(files) == 0 && base != "" && head != "") {
				client = gitlab.New(baseURL, token)
				ca := os.Getenv("CIROOTS_CA_CERT")
				if ca != "" {
					if err := client.SetCACertFile(ca); err != nil {
						return err
					}
				}
			}
			ctx := cmd.Context()
			if ctx == nil {
				ctx = context.Background()
			}
			res, err := impact.Analyze(ctx, snap, impact.Options{
				Project:      project,
				Base:         base,
				Head:         head,
				ChangedFiles: files,
				Client:       client,
			})
			if err != nil {
				return err
			}
			if err := printImpact(res); err != nil {
				return err
			}
			if !comment {
				return nil
			}
			noteProject := project
			if mrProject != "" {
				noteProject = mrProject
			}
			updated, err := client.UpsertMRNote(ctx, noteProject, commentMR, impact.NoteMarker, impact.NoteBody(res))
			if err != nil {
				return fmt.Errorf("comment on MR !%d (token needs api scope): %w", commentMR, err)
			}
			verb := "created"
			if updated {
				verb = "updated"
			}
			_, _ = fmt.Fprintf(os.Stderr, "%s impact note on MR !%d\n", verb, commentMR)
			return nil
		},
	}
	cmd.Flags().StringVar(&project, "project", "", "templates project path_with_namespace")
	cmd.Flags().StringVar(&mrProject, "mr-project", "", "project path or ID that owns the MR for --comment-mr (default: --project)")
	cmd.Flags().StringVar(&base, "base", "", "base ref (tag/sha/branch)")
	cmd.Flags().StringVar(&head, "head", "", "head ref")
	cmd.Flags().StringSliceVar(&files, "files", nil, "explicit changed file paths (skip compare API)")
	cmd.Flags().IntVar(&commentMR, "comment-mr", 0, "create or update the impact note on this MR IID (token with api scope)")
	cmd.Flags().BoolVar(&example, "example-job", false, "print an example .gitlab-ci.yml (snapshot + MR impact jobs)")
	cmd.Flags().StringVar(&pinVersion, "pin-version", "", "with --example-job: pin CIROOTS_VERSION (semver without leading v; default: derived from binary)")
	cmd.Flags().StringVar(&baseURL, "url", "", "GitLab base URL")
	cmd.Flags().StringVar(&token, "token", "", "GitLab token")
	return cmd
}

func printImpact(res *impact.Result) error {
	o := outOpts()
	format := effectiveFormat(o.Format, output.FormatMarkdown)
	switch format {
	case output.FormatJSON:
		return output.WriteJSON(os.Stdout, res)
	case output.FormatCSV, output.FormatTable, output.FormatCompact:
		rows := make([][]string, 0, len(res.Affected))
		for _, a := range res.Affected {
			rows = append(rows, []string{a.ConsumerProject, a.ConsumerFile, a.TemplatePath, a.TemplateRef, pinLabel(a.Pinned, a.Moving, a.RefKind, "")})
		}
		if format == output.FormatCSV {
			return output.WriteCSV(os.Stdout, []string{"consumer", "file", "template", "ref", "pin"}, rows)
		}
		output.Section(o, fmt.Sprintf("impact %s  affected=%d moving=%d pinned=%d local=%d",
			res.Project, len(res.Affected), res.Moving, res.Pinned, res.Local))
		if res.Partial {
			_, _ = fmt.Fprintf(os.Stderr, "warning: partial snapshot (%s) — impact may be incomplete\n", res.PartialReason)
		}
		if res.UnresolvedIncludes > 0 {
			_, _ = fmt.Fprintf(os.Stderr, "warning: %d unresolved include(s) may hide consumers\n", res.UnresolvedIncludes)
		}
		output.PrintTable(o, []string{"CONSUMER", "FILE", "TEMPLATE", "REF", "PIN"}, rows)
		return nil
	default:
		_, _ = fmt.Fprint(os.Stdout, impact.Markdown(res))
		return nil
	}
}
