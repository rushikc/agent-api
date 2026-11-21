package ui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

func alignRows(rows [][]string, flexCol, maxWidth int) [][]string {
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
	const gap = 2
	total := 0
	for i, w := range widths {
		if i > 0 {
			total += gap
		}
		total += w
	}
	if maxWidth > 0 && total > maxWidth && flexCol >= 0 && flexCol < cols {
		over := total - maxWidth
		newW := widths[flexCol] - over
		if newW < 1 {
			newW = 1
		}
		widths[flexCol] = newW
		for i := range out {
			out[i][flexCol] = truncateDisplay(out[i][flexCol], newW)
		}
	}
	for i := range out {
		for j := range out[i] {
			out[i][j] = padDisplay(out[i][j], widths[j])
		}
	}
	return out
}

func joinCells(cells []string) string {
	return strings.Join(cells, "  ")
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
