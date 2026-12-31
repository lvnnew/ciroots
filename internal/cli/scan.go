package cli

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/lvnnew/ciroots/internal/output"
	"github.com/lvnnew/ciroots/internal/scan"
)

func newScanCmd() *cobra.Command {
	var (
		group             string
		projects          []string
		outPath           string
		baseURL           string
		token             string
		localDir          string
		archived          bool
		concurrency       int
		fetchRemote       bool
		timeout           time.Duration
		varFlags          []string
		varsFile          string
		expandProjectVars bool
		templateProjects  []string
		discoverTemplates bool
		caCert            string
	)

	cmd := &cobra.Command{
		Use:   "scan",
		Short: "Scan GitLab projects (or local checkouts) and write a JSON snapshot",
		Example: `  ciroots scan --group acme/platform -o snapshot.json
  ciroots scan --project acme/api --project acme/web -o snapshot.json
  ciroots scan --local ./checkouts -o snapshot.json
  ciroots scan --group acme --timeout 10m -o snap.json
  ciroots scan --group acme --var TPL_REF=v1.2.0 --expand-project-vars -o snap.json
  CIROOTS_TOKEN=glpat-… CIROOTS_URL=https://gitlab.example.com ciroots scan --group acme -o snap.json`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if outPath == "" {
				outPath = "snapshot.json"
			}
			if token == "" {
				token = os.Getenv("CIROOTS_TOKEN")
			}
			if token == "" {
				token = os.Getenv("GITLAB_TOKEN")
			}
			if baseURL == "" {
				baseURL = os.Getenv("CIROOTS_URL")
			}
			if baseURL == "" {
				baseURL = os.Getenv("GITLAB_URL")
			}
			if baseURL == "" {
				baseURL = "https://gitlab.com"
			}
			if caCert == "" {
				caCert = os.Getenv("CIROOTS_CA_CERT")
			}

			known, err := scan.ParseVarFlags(varFlags)
			if err != nil {
				return err
			}
			if varsFile != "" {
				fromFile, err := scan.LoadVarsFile(varsFile)
				if err != nil {
					return err
				}
				for k, v := range fromFile {
					if _, exists := known[k]; !exists {
						known[k] = v
					}
				}
			}

			ctx := cmd.Context()
			if ctx == nil {
				ctx = context.Background()
			}
			start := time.Now()
			// Progress always goes to stderr (no -v required) so large-group scans stay usable.
			progress := func(msg string) {
				_, _ = fmt.Fprintln(os.Stderr, msg)
			}
			snap, err := scan.Run(ctx, scan.Options{
				BaseURL:           baseURL,
				Token:             token,
				Group:             group,
				Projects:          projects,
				IncludeArchived:   archived,
				Concurrency:       concurrency,
				LocalDir:          localDir,
				KnownVars:         known,
				ExpandProjectVars: expandProjectVars,
				TemplateProjects:  templateProjects,
				DiscoverTemplates: discoverTemplates || len(templateProjects) > 0,
				CACertFile:        caCert,
				FetchRemotes:      fetchRemote,
				Progress:          progress,
				Timeout:           timeout,
			})
			if err != nil {
				return err
			}
			if err := snap.Save(outPath); err != nil {
				return err
			}
			o := outOpts()
			summary := fmt.Sprintf(
				"wrote %s  projects=%d files=%d edges=%d warnings=%d  (%s)",
				outPath, snap.Meta.ProjectN, snap.Meta.FileN, snap.Meta.EdgeN, len(snap.Warnings),
				time.Since(start).Round(time.Millisecond),
			)
			if snap.Meta.Partial {
				summary += "  PARTIAL: " + snap.Meta.PartialReason
				_, _ = fmt.Fprintln(os.Stderr, "warning: partial snapshot —", snap.Meta.PartialReason)
				output.Summary(o, summary)
				return &ExitCodeError{
					Code: scan.ExitPartial,
					Msg:  fmt.Sprintf("partial snapshot written to %s (%s); exit %d", outPath, snap.Meta.PartialReason, scan.ExitPartial),
				}
			}
			output.Summary(o, summary)
			if flagVerbose && len(snap.Warnings) > 0 {
				for _, w := range snap.Warnings {
					_, _ = fmt.Fprintln(os.Stdout, "warn:", w)
				}
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&group, "group", "", "GitLab group path (includes subgroups)")
	cmd.Flags().StringSliceVar(&projects, "project", nil, "project path_with_namespace (repeatable)")
	cmd.Flags().StringVarP(&outPath, "out", "o", "snapshot.json", "output snapshot path")
	cmd.Flags().StringVar(&baseURL, "url", "", "GitLab base URL (env: CIROOTS_URL)")
	cmd.Flags().StringVar(&token, "token", "", "GitLab token with read_api (env: CIROOTS_TOKEN)")
	cmd.Flags().StringVar(&localDir, "local", "", "scan a directory of local checkouts instead of the API")
	cmd.Flags().BoolVar(&archived, "archived", false, "include archived projects")
	cmd.Flags().IntVar(&concurrency, "concurrency", 8, "bounded concurrent API fetches")
	cmd.Flags().BoolVar(&fetchRemote, "fetch-remote", false, "fetch remote: includes (off by default)")
	cmd.Flags().DurationVar(&timeout, "timeout", 0, "overall scan timeout (e.g. 10m); writes a partial snapshot if projects were already listed, else exits 1")
	cmd.Flags().StringArrayVar(&varFlags, "var", nil, "known CI variable KEY=VALUE for include-path expansion (repeatable; never stored in snapshot)")
	cmd.Flags().StringVar(&varsFile, "vars-file", "", "file of KEY=VALUE lines for include-path expansion")
	cmd.Flags().BoolVar(&expandProjectVars, "expand-project-vars", false, "opt-in: fetch only referenced project/group CI variables (never lists or stores others)")
	cmd.Flags().StringSliceVar(&templateProjects, "template-project", nil, "project path to walk for unused YAML templates (repeatable)")
	cmd.Flags().BoolVar(&discoverTemplates, "discover-templates", true, "walk auto-detected template repos for unreferenced YAML (disable with --discover-templates=false)")
	cmd.Flags().StringVar(&caCert, "ca-cert", "", "PEM CA bundle for TLS (env: CIROOTS_CA_CERT)")

	_ = strings.TrimSpace
	return cmd
}
