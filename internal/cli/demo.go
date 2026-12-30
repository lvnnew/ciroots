package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/lvnnew/ciroots/internal/output"
	"github.com/lvnnew/ciroots/internal/snapshot"
)

func newDemoCmd() *cobra.Command {
	var writeReport string
	cmd := &cobra.Command{
		Use:   "demo",
		Short: "Run showcase commands against the embedded ~40-project dataset",
		Example: `  ciroots demo
  ciroots demo --report report.html`,
		RunE: func(cmd *cobra.Command, args []string) error {
			path, err := materializeDemo()
			if err != nil {
				return err
			}
			o := outOpts()
			output.Section(o, "ciroots demo")
			output.Summary(o, "snapshot: "+path+"  (invented names: northwind/*)")

			exe, err := os.Executable()
			if err != nil {
				return err
			}
			steps := []struct {
				name string
				args []string
			}{
				{"who-uses", []string{"who-uses", "northwind/ci-templates:templates/go-test.yml", "--snapshot", path}},
				{"what-uses", []string{"what-uses", "northwind/payments/payments-api", "--snapshot", path}},
				{"audit", []string{"audit", "--snapshot", path}},
				{"impact", []string{"impact", "--project", "northwind/ci-templates", "--files", "templates/go-test.yml", "--snapshot", path, "--format", "table"}},
				{"graph", []string{"graph", "--snapshot", path, "--focus", "ci-templates"}},
			}
			for _, s := range steps {
				_, _ = fmt.Fprintf(os.Stdout, "\n═══ demo: %s ═══\n", s.name)
				c := exec.Command(exe, s.args...)
				c.Stdout = os.Stdout
				c.Stderr = os.Stderr
				if err := c.Run(); err != nil {
					return fmt.Errorf("demo step %s: %w", s.name, err)
				}
			}
			if writeReport != "" {
				_, _ = fmt.Fprintf(os.Stdout, "\n═══ demo: report ═══\n")
				c := exec.Command(exe, "report", "--snapshot", path, "-o", writeReport)
				c.Stdout = os.Stdout
				c.Stderr = os.Stderr
				if err := c.Run(); err != nil {
					return err
				}
			} else {
				output.Summary(o, "tip: ciroots demo --report report.html")
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&writeReport, "report", "", "also write HTML report to this path")
	return cmd
}

func materializeDemo() (string, error) {
	cwd, _ := os.Getwd()
	candidates := []string{
		snapshot.DemoPath(),
		filepath.Join(cwd, snapshot.DemoPath()),
	}
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			abs, _ := filepath.Abs(p)
			return abs, nil
		}
	}
	snap, err := snapshot.LoadDemo()
	if err != nil {
		return "", err
	}
	tmp := filepath.Join(os.TempDir(), "ciroots-demo.json")
	if err := snap.Save(tmp); err != nil {
		return "", err
	}
	return tmp, nil
}
