package output

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"golang.org/x/term"
)

type Format string

const (
	FormatAuto     Format = "auto"
	FormatTable    Format = "table"
	FormatCompact  Format = "compact"
	FormatJSON     Format = "json"
	FormatCSV      Format = "csv"
	FormatMarkdown Format = "markdown"
	FormatMermaid  Format = "mermaid"
	FormatDOT      Format = "dot"
)

type Options struct {
	Format  Format
	NoColor bool
	Wide    bool
	Writer  io.Writer
}

func (o Options) writer() io.Writer {
	if o.Writer != nil {
		return o.Writer
	}
	return os.Stdout
}

func (o Options) ColorEnabled() bool {
	if o.NoColor || os.Getenv("NO_COLOR") != "" {
		return false
	}
	return term.IsTerminal(int(os.Stdout.Fd()))
}

func TerminalWidth() int {
	w, _, err := term.GetSize(int(os.Stdout.Fd()))
	if err != nil || w <= 0 {
		return 100
	}
	return w
}

var (
	headerStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("39"))
	mutedStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("245"))
	accentStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("51"))
	warnStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("208"))
	okStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("78"))
)

func ParseFormat(s string) (Format, error) {
	switch Format(strings.ToLower(strings.TrimSpace(s))) {
	case FormatAuto, FormatTable, FormatCompact, FormatJSON, FormatCSV, FormatMarkdown, FormatMermaid, FormatDOT:
		return Format(strings.ToLower(s)), nil
	default:
		return "", fmt.Errorf("invalid format %q (auto|compact|table|json|csv|markdown|mermaid|dot)", s)
	}
}

func WriteJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func WriteCSV(w io.Writer, header []string, rows [][]string) error {
	cw := csv.NewWriter(w)
	if err := cw.Write(header); err != nil {
		return err
	}
	for _, row := range rows {
		if err := cw.Write(row); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

func WriteMarkdownTable(w io.Writer, header []string, rows [][]string) error {
	if _, err := fmt.Fprintln(w, "| "+strings.Join(header, " | ")+" |"); err != nil {
		return err
	}
	sep := make([]string, len(header))
	for i := range sep {
		sep[i] = "---"
	}
	if _, err := fmt.Fprintln(w, "| "+strings.Join(sep, " | ")+" |"); err != nil {
		return err
	}
	for _, row := range rows {
		cells := make([]string, len(row))
		for i, c := range row {
			cells[i] = strings.ReplaceAll(c, "|", "\\|")
		}
		if _, err := fmt.Fprintln(w, "| "+strings.Join(cells, " | ")+" |"); err != nil {
			return err
		}
	}
	return nil
}

func PrintTable(o Options, header []string, rows [][]string) {
	w := o.writer()
	width := TerminalWidth()
	widths := fitWidths(header, rows, width, o.Wide)
	color := o.ColorEnabled()
	hdr := renderRow(header, widths)
	if color {
		hdr = headerStyle.Render(hdr)
	}
	_, _ = fmt.Fprintln(w, hdr)
	for _, row := range rows {
		_, _ = fmt.Fprintln(w, renderRow(truncateRow(row, widths), widths))
	}
}

func fitWidths(header []string, rows [][]string, termWidth int, wide bool) []int {
	w := make([]int, len(header))
	for i, h := range header {
		w[i] = len(h)
	}
	for _, row := range rows {
		for i, c := range row {
			if i < len(w) && len(c) > w[i] {
				w[i] = len(c)
			}
		}
	}
	if wide {
		return w
	}
	// Shrink to terminal: leave gaps between columns
	gap := 2 * (len(w) - 1)
	total := gap
	for _, x := range w {
		total += x
	}
	if total <= termWidth || termWidth < 40 {
		return w
	}
	over := total - termWidth
	// Shrink longest columns first
	for over > 0 {
		maxi := 0
		for i := range w {
			if w[i] > w[maxi] {
				maxi = i
			}
		}
		if w[maxi] <= 8 {
			break
		}
		w[maxi]--
		over--
	}
	return w
}

func truncateRow(row []string, widths []int) []string {
	out := make([]string, len(row))
	for i, c := range row {
		if i < len(widths) && len(c) > widths[i] {
			if widths[i] <= 1 {
				out[i] = c[:widths[i]]
			} else {
				out[i] = c[:widths[i]-1] + "…"
			}
		} else {
			out[i] = c
		}
	}
	return out
}

func renderRow(cells []string, widths []int) string {
	parts := make([]string, len(widths))
	for i := range widths {
		cell := ""
		if i < len(cells) {
			cell = cells[i]
		}
		parts[i] = padRight(cell, widths[i])
	}
	return strings.Join(parts, "  ")
}

func padRight(s string, n int) string {
	if len(s) >= n {
		return s
	}
	return s + strings.Repeat(" ", n-len(s))
}

func Muted(o Options, s string) string {
	if o.ColorEnabled() {
		return mutedStyle.Render(s)
	}
	return s
}

func Accent(o Options, s string) string {
	if o.ColorEnabled() {
		return accentStyle.Render(s)
	}
	return s
}

func SeverityBadge(sev string, color bool) string {
	text := strings.ToUpper(sev)
	if !color {
		return text
	}
	switch strings.ToLower(sev) {
	case "critical":
		return lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("255")).Background(lipgloss.Color("196")).Render(" " + text + " ")
	case "high":
		return lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("255")).Background(lipgloss.Color("208")).Render(" " + text + " ")
	case "medium":
		return lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("0")).Background(lipgloss.Color("228")).Render(" " + text + " ")
	case "low":
		return lipgloss.NewStyle().Foreground(lipgloss.Color("255")).Background(lipgloss.Color("33")).Render(" " + text + " ")
	default:
		return lipgloss.NewStyle().Foreground(lipgloss.Color("252")).Background(lipgloss.Color("240")).Render(" " + text + " ")
	}
}

func Summary(o Options, line string) {
	_, _ = fmt.Fprintln(o.writer(), Muted(o, line))
}

func Section(o Options, title string) {
	_, _ = fmt.Fprintln(o.writer(), Accent(o, title))
}
