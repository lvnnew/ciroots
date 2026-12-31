package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/lvnnew/ciroots/internal/output"
	"github.com/lvnnew/ciroots/internal/version"
)

var (
	flagSnapshot string
	flagFormat   string
	flagNoColor  bool
	flagWide     bool
	flagVerbose  bool
	flagFailOn   string
)

func Execute() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return newRootCmd().ExecuteContext(ctx)
}

func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "ciroots",
		Short: "Map shared GitLab CI templates: who uses what, what breaks if you change it",
		Long: `ciroots maps include graphs across GitLab projects (self-managed or gitlab.com).

Scan once into a JSON snapshot, then query offline:
  who-uses · what-uses · graph · impact · audit · report

Examples:
  ciroots demo
  ciroots scan --group mygroup -o snapshot.json
  ciroots who-uses ci-templates:templates/go.yml --snapshot snapshot.json
  ciroots impact --project ci-templates --base v1.2.0 --head HEAD -s snapshot.json
  ciroots report -s snapshot.json -o report.html`,
		Version:       version.String(),
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			return validateGlobalFlags()
		},
	}

	root.PersistentFlags().StringVarP(&flagSnapshot, "snapshot", "s", "", "path to snapshot JSON (env: CIROOTS_SNAPSHOT)")
	root.PersistentFlags().StringVar(&flagFormat, "format", "auto", "output format: auto|compact|table|json|csv|markdown|mermaid|dot")
	root.PersistentFlags().StringVar(&flagFailOn, "fail-on", "", "exit 2 if audit findings ≥ severity (critical|high|medium|low|info)")
	root.PersistentFlags().BoolVar(&flagNoColor, "no-color", false, "disable ANSI colors (also respects NO_COLOR)")
	root.PersistentFlags().BoolVar(&flagWide, "wide", false, "do not truncate columns")
	root.PersistentFlags().BoolVarP(&flagVerbose, "verbose", "v", false, "verbose logging")

	root.AddCommand(
		newScanCmd(),
		newWhoUsesCmd(),
		newWhatUsesCmd(),
		newGraphCmd(),
		newImpactCmd(),
		newAuditCmd(),
		newReportCmd(),
		newDemoCmd(),
		newVersionCmd(),
	)
	root.InitDefaultCompletionCmd()
	return root
}

func validateGlobalFlags() error {
	if flagFormat != "" {
		if _, err := output.ParseFormat(flagFormat); err != nil {
			return err
		}
	}
	if flagFailOn != "" {
		switch strings.ToLower(flagFailOn) {
		case "critical", "high", "medium", "low", "info":
		default:
			return fmt.Errorf("invalid --fail-on %q (critical|high|medium|low|info)", flagFailOn)
		}
	}
	return nil
}

func outOpts() output.Options {
	f, _ := output.ParseFormat(flagFormat)
	return output.Options{Format: f, NoColor: flagNoColor, Wide: flagWide}
}

func resolveSnapshotPath() string {
	if flagSnapshot != "" {
		return flagSnapshot
	}
	if v := os.Getenv("CIROOTS_SNAPSHOT"); v != "" {
		return v
	}
	return ""
}

type ExitCodeError struct {
	Code int
	Msg  string
}

func (e *ExitCodeError) Error() string { return e.Msg }

func ExitWithError(err error) {
	if err == nil {
		return
	}
	var ec *ExitCodeError
	if errors.As(err, &ec) {
		_, _ = fmt.Fprintln(os.Stderr, ec.Msg)
		os.Exit(ec.Code)
	}
	_, _ = fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(1)
}
