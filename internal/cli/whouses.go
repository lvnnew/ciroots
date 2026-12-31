package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/lvnnew/ciroots/internal/output"
	"github.com/lvnnew/ciroots/internal/query"
	"github.com/lvnnew/ciroots/internal/snapshot"
)

func newWhoUsesCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "who-uses <template-or-project:file[.job]>",
		Short: "Show consumer projects/jobs for a shared template",
		Example: `  ciroots who-uses templates/go-test.yml -s snapshot.json
  ciroots who-uses ci-templates:templates/go-test.yml -s snapshot.json
  ciroots who-uses ci-templates:templates/go-test.yml.build -s snapshot.json --format json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			snap, err := loadSnapshot()
			if err != nil {
				return err
			}
			if snap.Meta.Partial {
				_, _ = fmt.Fprintf(os.Stderr, "warning: partial snapshot (%s) — results may be incomplete\n", snap.Meta.PartialReason)
			}
			if n := query.CountUnresolvedIncludes(snap); n > 0 {
				_, _ = fmt.Fprintf(os.Stderr, "warning: %s\n", query.UnresolvedWarning(n))
			}
			usages, err := query.WhoUses(snap, args[0])
			if err != nil {
				return err
			}
			return printUsages(usages, args[0])
		},
	}
	return cmd
}

func newWhatUsesCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "what-uses <project>",
		Short: "List templates included by a project",
		Example: `  ciroots what-uses acme/payments-api -s snapshot.json
  ciroots what-uses acme/payments-api -s snapshot.json --format markdown`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			snap, err := loadSnapshot()
			if err != nil {
				return err
			}
			res, err := query.WhatUses(snap, args[0])
			if err != nil {
				return err
			}
			o := outOpts()
			switch effectiveFormat(o.Format, output.FormatCompact) {
			case output.FormatJSON:
				return output.WriteJSON(os.Stdout, res)
			case output.FormatCSV:
				rows := make([][]string, 0, len(res.Templates))
				for _, t := range res.Templates {
					rows = append(rows, []string{res.Project, t})
				}
				return output.WriteCSV(os.Stdout, []string{"project", "template"}, rows)
			case output.FormatMarkdown:
				rows := make([][]string, 0, len(res.Templates))
				for _, t := range res.Templates {
					rows = append(rows, []string{t})
				}
				_, _ = fmt.Fprintf(os.Stdout, "### what-uses `%s` (%d)\n\n", res.Project, res.Count)
				return output.WriteMarkdownTable(os.Stdout, []string{"template"}, rows)
			default:
				output.Section(o, fmt.Sprintf("what-uses %s  (%d includes)", res.Project, res.Count))
				rows := make([][]string, 0, len(res.Templates))
				for _, t := range res.Templates {
					rows = append(rows, []string{t})
				}
				output.PrintTable(o, []string{"TEMPLATE"}, rows)
				return nil
			}
		},
	}
	return cmd
}

func printUsages(usages []query.Usage, target string) error {
	o := outOpts()
	switch effectiveFormat(o.Format, output.FormatCompact) {
	case output.FormatJSON:
		return output.WriteJSON(os.Stdout, usages)
	case output.FormatCSV:
		rows := make([][]string, 0, len(usages))
		for _, u := range usages {
			rows = append(rows, []string{u.ConsumerProject, u.ConsumerFile, u.ToRef, u.RefKind, fmt.Sprintf("%v", u.Pinned), u.EdgeKind})
		}
		return output.WriteCSV(os.Stdout, []string{"project", "file", "ref", "ref_kind", "pinned", "kind"}, rows)
	case output.FormatMarkdown:
		rows := make([][]string, 0, len(usages))
		for _, u := range usages {
			rows = append(rows, []string{u.ConsumerProject, u.ConsumerFile, u.ToRef, pinLabel(u.Pinned, u.Moving, u.RefKind, u.EdgeKind), u.EdgeKind})
		}
		_, _ = fmt.Fprintf(os.Stdout, "### who-uses `%s` (%d)\n\n", target, len(usages))
		return output.WriteMarkdownTable(os.Stdout, []string{"project", "file", "ref", "pin", "kind"}, rows)
	default:
		output.Section(o, fmt.Sprintf("who-uses %s  (%d consumers)", target, len(usages)))
		if len(usages) == 0 {
			output.Summary(o, "no consumers found in snapshot")
			return nil
		}
		rows := make([][]string, 0, len(usages))
		for _, u := range usages {
			chain := ""
			if len(u.Chain) > 0 {
				hops := len(u.Chain) - 1
				if hops == 1 {
					chain = "1 hop"
				} else {
					chain = fmt.Sprintf("%d hops", hops)
				}
			}
			rows = append(rows, []string{u.ConsumerProject, u.ConsumerFile, u.ToRef, pinLabel(u.Pinned, u.Moving, u.RefKind, u.EdgeKind), u.EdgeKind, chain})
		}
		output.PrintTable(o, []string{"PROJECT", "FILE", "REF", "PIN", "KIND", "CHAIN"}, rows)
		return nil
	}
}

func loadSnapshot() (*snapshot.Snapshot, error) {
	path := resolveSnapshotPath()
	if path == "" {
		return nil, fmt.Errorf("provide --snapshot / -s (or CIROOTS_SNAPSHOT), or run: ciroots demo")
	}
	return snapshot.Load(path)
}

func effectiveFormat(f, def output.Format) output.Format {
	if f == output.FormatAuto || f == "" {
		return def
	}
	return f
}
