package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/lvnnew/ciroots/internal/audit"
	"github.com/lvnnew/ciroots/internal/output"
)

func newAuditCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "audit",
		Short: "Find unpinned includes, broken refs, unused templates, version spread",
		Example: `  ciroots audit -s snapshot.json
  ciroots audit -s snapshot.json --fail-on high
  ciroots audit -s snapshot.json --format json`,
		RunE: func(cmd *cobra.Command, args []string) error {
			snap, err := loadSnapshot()
			if err != nil {
				return err
			}
			if snap.Meta.Partial {
				_, _ = fmt.Fprintf(os.Stderr, "warning: partial snapshot (%s) — audit may be incomplete\n", snap.Meta.PartialReason)
			}
			rep := audit.Run(snap)
			o := outOpts()
			failOn := flagFailOn

			switch effectiveFormat(o.Format, output.FormatTable) {
			case output.FormatJSON:
				if err := output.WriteJSON(os.Stdout, rep); err != nil {
					return err
				}
			case output.FormatCSV:
				rows := make([][]string, 0, len(rep.Findings))
				for _, f := range rep.Findings {
					rows = append(rows, []string{string(f.Severity), f.Rule, f.Project, f.File, f.Message})
				}
				if err := output.WriteCSV(os.Stdout, []string{"severity", "rule", "project", "file", "message"}, rows); err != nil {
					return err
				}
			case output.FormatMarkdown:
				rows := make([][]string, 0, len(rep.Findings))
				for _, f := range rep.Findings {
					rows = append(rows, []string{string(f.Severity), f.Rule, f.Project, f.File, f.Message})
				}
				_, _ = fmt.Fprintf(os.Stdout, "### audit (%d findings)\n\n", len(rep.Findings))
				if err := output.WriteMarkdownTable(os.Stdout, []string{"severity", "rule", "project", "file", "message"}, rows); err != nil {
					return err
				}
			default:
				output.Section(o, fmt.Sprintf("audit  findings=%d  critical=%d high=%d medium=%d low=%d info=%d",
					rep.Counts["total"], rep.Counts["critical"], rep.Counts["high"], rep.Counts["medium"], rep.Counts["low"], rep.Counts["info"]))
				rows := make([][]string, 0, len(rep.Findings))
				color := o.ColorEnabled()
				for _, f := range rep.Findings {
					sev := output.SeverityBadge(string(f.Severity), color)
					rows = append(rows, []string{sev, f.Rule, f.Project, f.File, f.Message})
				}
				output.PrintTable(o, []string{"SEV", "RULE", "PROJECT", "FILE", "MESSAGE"}, rows)
			}

			if failOn != "" && rep.FailOn(failOn) {
				return &ExitCodeError{Code: 2, Msg: fmt.Sprintf("audit failed: findings at or above %s", failOn)}
			}
			return nil
		},
	}
	return cmd
}
