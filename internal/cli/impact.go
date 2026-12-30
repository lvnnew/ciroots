package cli

import (
	"context"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/lvnnew/ciroots/internal/gitlab"
	"github.com/lvnnew/ciroots/internal/impact"
	"github.com/lvnnew/ciroots/internal/output"
)

func newImpactCmd() *cobra.Command {
	var (
		project string
		base    string
		head    string
		files   []string
		lint    bool
		example bool
		baseURL string
		token   string
	)
	cmd := &cobra.Command{
		Use:   "impact",
		Short: "Show which consumers are affected by template changes",
		Example: `  ciroots impact --project acme/ci-templates --base v1.2.0 --head HEAD -s snapshot.json
  ciroots impact --project acme/ci-templates --files templates/go.yml -s snapshot.json
  ciroots impact --example-job`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if example {
				_, _ = fmt.Fprint(os.Stdout, impact.ExampleJob())
				return nil
			}
			if project == "" {
				return fmt.Errorf("--project is required")
			}
			snap, err := loadSnapshot()
			if err != nil {
				return err
			}
			if token == "" {
				token = os.Getenv("CIROOTS_TOKEN")
			}
			if baseURL == "" {
				baseURL = os.Getenv("CIROOTS_URL")
			}
			if baseURL == "" {
				baseURL = "https://gitlab.com"
			}
			var client *gitlab.Client
			// Compare works anonymously for public projects; lint still needs a token when required by the instance.
			if lint || (len(files) == 0 && base != "" && head != "") {
				client = gitlab.New(baseURL, token)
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
				Lint:         lint,
				Client:       client,
			})
			if err != nil {
				return err
			}
			o := outOpts()
			switch effectiveFormat(o.Format, output.FormatMarkdown) {
			case output.FormatJSON:
				return output.WriteJSON(os.Stdout, res)
			case output.FormatCSV:
				rows := make([][]string, 0, len(res.Affected))
				for _, a := range res.Affected {
					rows = append(rows, []string{a.ConsumerProject, a.ConsumerFile, a.TemplatePath, a.TemplateRef, pinLabel(a.Pinned, a.Moving, a.RefKind)})
				}
				return output.WriteCSV(os.Stdout, []string{"consumer", "file", "template", "ref", "pin"}, rows)
			case output.FormatTable, output.FormatCompact:
				output.Section(o, fmt.Sprintf("impact %s  affected=%d moving=%d pinned=%d", project, len(res.Affected), res.Moving, res.Pinned))
				rows := make([][]string, 0, len(res.Affected))
				for _, a := range res.Affected {
					rows = append(rows, []string{a.ConsumerProject, a.ConsumerFile, a.TemplatePath, a.TemplateRef, pinLabel(a.Pinned, a.Moving, a.RefKind)})
				}
				output.PrintTable(o, []string{"CONSUMER", "FILE", "TEMPLATE", "REF", "PIN"}, rows)
				return nil
			default:
				_, _ = fmt.Fprint(os.Stdout, impact.Markdown(res))
				return nil
			}
		},
	}
	cmd.Flags().StringVar(&project, "project", "", "templates project path_with_namespace")
	cmd.Flags().StringVar(&base, "base", "", "base ref (tag/sha/branch)")
	cmd.Flags().StringVar(&head, "head", "", "head ref")
	cmd.Flags().StringSliceVar(&files, "files", nil, "explicit changed file paths (skip compare API)")
	cmd.Flags().BoolVar(&lint, "lint", false, "validate affected consumers via GitLab CI lint API")
	cmd.Flags().BoolVar(&example, "example-job", false, "print an example .gitlab-ci.yml job")
	cmd.Flags().StringVar(&baseURL, "url", "", "GitLab base URL")
	cmd.Flags().StringVar(&token, "token", "", "GitLab token")
	return cmd
}

func pinLabel(pinned, moving bool, refKind string) string {
	if pinned {
		return "pinned"
	}
	if moving {
		return "moving"
	}
	if refKind != "" && refKind != "n/a" {
		return refKind
	}
	return "local"
}
