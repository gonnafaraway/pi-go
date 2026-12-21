package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	gfm "github.com/yuin/goldmark/extension/ast"
)

func (r markdownRenderer) table(table *gfm.Table) string {
	widths := make([]int, len(table.Alignments))
	var rows [][]string
	for row := table.FirstChild(); row != nil; row = row.NextSibling() {
		values := make([]string, len(widths))
		i := 0
		for cell := row.FirstChild(); cell != nil && i < len(widths); cell = cell.NextSibling() {
			value := r.inline(cell, lipgloss.NewStyle().Bold(len(rows) == 0))
			values[i] = value
			// A single long cell should not amplify the size of every row.
			widths[i] = min(60, max(widths[i], ansi.StringWidth(value)))
			i++
		}
		rows = append(rows, values)
	}
	var out strings.Builder
	for i, row := range rows {
		if i > 0 {
			out.WriteByte('\n')
		}
		out.WriteRune('│')
		for j, value := range row {
			padding := max(0, widths[j]-ansi.StringWidth(value))
			left := 0
			switch table.Alignments[j] {
			case gfm.AlignRight:
				left = padding
			case gfm.AlignCenter:
				left = padding / 2
			}
			out.WriteString(strings.Repeat(" ", left+1))
			out.WriteString(value)
			out.WriteString(strings.Repeat(" ", padding-left+1))
			out.WriteRune('│')
		}
		if i == 0 {
			out.WriteString("\n├")
			for j, width := range widths {
				if j > 0 {
					out.WriteRune('┼')
				}
				out.WriteString(strings.Repeat("─", width+2))
			}
			out.WriteRune('┤')
		}
	}
	return out.String()
}
