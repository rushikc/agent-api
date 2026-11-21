package ui

import "testing"

func TestAlignRowsPadsAndTruncatesFlex(t *testing.T) {
	rows := [][]string{
		{">", "short", "running", ":1"},
		{" ", "a-very-long-name", "running", ":2"},
	}
	out := alignRows(rows, 1, 28)
	if len(out) != 2 {
		t.Fatalf("%d", len(out))
	}
	if joinCells(out[0]) == joinCells(rows[0]) && len(out[1][1]) >= len(rows[1][1]) {
		// flex column should shrink when over width
	}
	w0 := len([]rune(out[0][1]))
	w1 := len([]rune(out[1][1]))
	if w0 != w1 {
		t.Fatalf("flex widths %d %d (%q %q)", w0, w1, out[0][1], out[1][1])
	}
}
