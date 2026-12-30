package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/lvnnew/ciroots/internal/output"
	"github.com/lvnnew/ciroots/internal/query"
)

func newGraphCmd() *cobra.Command {
	var focus string
	cmd := &cobra.Command{
		Use:   "graph",
		Short: "Emit include graph as Mermaid or DOT",
		Example: `  ciroots graph -s snapshot.json
  ciroots graph -s snapshot.json --focus ci-templates --format mermaid
  ciroots graph -s snapshot.json --format dot > graph.dot`,
		RunE: func(cmd *cobra.Command, args []string) error {
			snap, err := loadSnapshot()
			if err != nil {
				return err
			}
			o := outOpts()
			f := effectiveFormat(o.Format, output.FormatMermaid)
			switch f {
			case output.FormatDOT:
				_, _ = fmt.Fprint(os.Stdout, query.GraphDOT(snap, focus))
			case output.FormatJSON:
				return output.WriteJSON(os.Stdout, map[string]any{
					"mermaid": query.GraphMermaid(snap, focus),
					"dot":     query.GraphDOT(snap, focus),
					"edges":   len(snap.Edges),
					"files":   len(snap.Files),
				})
			default:
				_, _ = fmt.Fprint(os.Stdout, query.GraphMermaid(snap, focus))
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&focus, "focus", "", "filter edges involving this project/path substring")
	return cmd
}
