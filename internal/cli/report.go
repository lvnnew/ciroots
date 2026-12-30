package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/lvnnew/ciroots/internal/audit"
	"github.com/lvnnew/ciroots/internal/output"
	"github.com/lvnnew/ciroots/internal/report"
)

func newReportCmd() *cobra.Command {
	var outPath string
	cmd := &cobra.Command{
		Use:   "report",
		Short: "Text summary or self-contained HTML dashboard",
		Example: `  ciroots report -s snapshot.json
  ciroots report -s snapshot.json -o report.html
  ciroots report -s snapshot.json --format json`,
		RunE: func(cmd *cobra.Command, args []string) error {
			snap, err := loadSnapshot()
			if err != nil {
				return err
			}
			rep := audit.Run(snap)
			data := report.Build(snap, rep)

			if outPath != "" {
				f, err := os.Create(outPath)
				if err != nil {
					return err
				}
				writeErr := report.WriteHTML(f, data)
				closeErr := f.Close()
				if writeErr != nil {
					return writeErr
				}
				if closeErr != nil {
					return closeErr
				}
				output.Summary(outOpts(), fmt.Sprintf("wrote %s", outPath))
				return nil
			}

			o := outOpts()
			switch effectiveFormat(o.Format, output.FormatTable) {
			case output.FormatJSON:
				return output.WriteJSON(os.Stdout, data)
			default:
				output.Section(o, "ciroots report")
				output.Summary(o, fmt.Sprintf(
					"projects=%d files=%d edges=%d findings=%d  source=%s",
					data.ProjectCount, data.FileCount, data.EdgeCount, data.FindingCount, data.Source,
				))
				rows := [][]string{
					{"projects", fmt.Sprintf("%d", data.ProjectCount)},
					{"files", fmt.Sprintf("%d", data.FileCount)},
					{"edges", fmt.Sprintf("%d", data.EdgeCount)},
					{"findings", fmt.Sprintf("%d", data.FindingCount)},
					{"moving includes", fmt.Sprintf("%d", data.MovingIncludes)},
					{"pinned includes", fmt.Sprintf("%d", data.PinnedIncludes)},
					{"broken", fmt.Sprintf("%d", data.BrokenIncludes)},
				}
				output.PrintTable(o, []string{"METRIC", "VALUE"}, rows)
				if len(rep.Findings) > 0 {
					output.Section(o, "top findings")
					n := 10
					if len(rep.Findings) < n {
						n = len(rep.Findings)
					}
					frows := make([][]string, 0, n)
					for i := 0; i < n; i++ {
						f := rep.Findings[i]
						frows = append(frows, []string{string(f.Severity), f.Rule, f.Project, f.Message})
					}
					output.PrintTable(o, []string{"SEV", "RULE", "PROJECT", "MESSAGE"}, frows)
				}
				output.Summary(o, "tip: ciroots report -s snapshot.json -o report.html")
				return nil
			}
		},
	}
	cmd.Flags().StringVarP(&outPath, "out", "o", "", "write self-contained HTML report to this path")
	return cmd
}
