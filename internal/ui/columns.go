package ui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// shrinkCol is a column that may be truncated so a row fits maxWidth.
// Min 0 means the column may be dropped entirely.
type shrinkCol struct {
	Col int
	Min int
}

func alignRows(rows [][]string, maxWidth int, shrink ...shrinkCol) [][]string {
	if len(rows) == 0 {
		return rows
	}
	cols := 0
	for _, r := range rows {
		if len(r) > cols {
			cols = len(r)
		}
	}
	out := make([][]string, len(rows))
	widths := make([]int, cols)
	for i, r := range rows {
		out[i] = make([]string, cols)
		for j := 0; j < cols; j++ {
			cell := ""
			if j < len(r) {
				cell = r[j]
			}
			out[i][j] = cell
			if w := lipgloss.Width(cell); w > widths[j] {
				widths[j] = w
			}
		}
	}
	if maxWidth > 0 {
		for _, sc := range shrink {
			if sc.Col < 0 || sc.Col >= cols {
				continue
			}
			total := columnsTotal(widths)
			if total <= maxWidth {
				break
			}
			over := total - maxWidth
			minW := sc.Min
			if minW < 0 {
				minW = 0
			}
			can := widths[sc.Col] - minW
			if can <= 0 {
				continue
			}
			cut := over
			if cut > can {
				cut = can
			}
			widths[sc.Col] -= cut
		}
		for i := range out {
			for j := range out[i] {
				out[i][j] = truncateDisplay(out[i][j], widths[j])
			}
		}
	}
	for i := range out {
		for j := range out[i] {
			out[i][j] = padDisplay(out[i][j], widths[j])
		}
	}
	return out
}

func columnsTotal(widths []int) int {
	const gap = 2
	total := 0
	n := 0
	for _, w := range widths {
		if w <= 0 {
			continue
		}
		if n > 0 {
			total += gap
		}
		total += w
		n++
	}
	return total
}

func joinCells(cells []string) string {
	parts := make([]string, 0, len(cells))
	for _, c := range cells {
		if c == "" {
			continue
		}
		parts = append(parts, c)
	}
	return strings.Join(parts, "  ")
}

func fitLine(cells []string, maxWidth int) string {
	line := joinCells(cells)
	if maxWidth > 0 {
		line = ansi.Truncate(line, maxWidth, "…")
	}
	return line
}

func padTruncate(s string, w int) string {
	if w <= 0 {
		return ansi.Truncate(s, 0, "")
	}
	s = ansi.Truncate(s, w, "…")
	return padDisplay(s, w)
}

func clampTop(s string, n int) string {
	if n <= 0 {
		return s
	}
	lines := strings.Split(s, "\n")
	if len(lines) <= n {
		return s
	}
	return strings.Join(lines[:n], "\n")
}

func lineCount(s string) int {
	if s == "" {
		return 0
	}
	return strings.Count(s, "\n") + 1
}

func padDisplay(s string, w int) string {
	dw := lipgloss.Width(s)
	if dw >= w {
		return s
	}
	return s + strings.Repeat(" ", w-dw)
}

func truncateDisplay(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= w {
		return s
	}
	const ellipsis = "…"
	if w <= lipgloss.Width(ellipsis) {
		return ellipsis
	}
	r := []rune(s)
	for len(r) > 0 {
		r = r[:len(r)-1]
		cand := string(r) + ellipsis
		if lipgloss.Width(cand) <= w {
			return cand
		}
	}
	return ellipsis
}
