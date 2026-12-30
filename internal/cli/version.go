package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/lvnnew/ciroots/internal/version"
)

func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print version, commit, and build date",
		RunE: func(cmd *cobra.Command, args []string) error {
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "ciroots %s\ncommit: %s\ndate:   %s\n",
				version.Version, version.Commit, version.Date)
			return nil
		},
	}
}
