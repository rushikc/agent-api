package ui

import "testing"

func TestAlignRowsPadsAndTruncatesFlex(t *testing.T) {
	rows := [][]string{
		{">", "short", "running", ":1"},
		{" ", "a-very-long-name", "running", ":2"},
	}
	out := alignRows(rows, 28, shrinkCol{Col: 1, Min: 1})
	if len(out) != 2 {
		t.Fatalf("%d", len(out))
	}
	w0 := len([]rune(out[0][1]))
	w1 := len([]rune(out[1][1]))
	if w0 != w1 {
		t.Fatalf("flex widths %d %d (%q %q)", w0, w1, out[0][1], out[1][1])
	}
	if lipWidth := len([]rune(joinCells(out[1]))); lipWidth > 28 {
		t.Fatalf("row too wide %d %q", lipWidth, joinCells(out[1]))
	}
}

func TestAlignRowsDropsMinZeroColumn(t *testing.T) {
	rows := [][]string{
		{">", "[x]", "firebase-gmail-kickstart", "/very/long/path/here", "go", "feature/static-demo-page-v2", "3h", "added"},
	}
	out := alignRows(rows, 75,
		shrinkCol{Col: 3, Min: 0},
		shrinkCol{Col: 5, Min: 8},
		shrinkCol{Col: 2, Min: 10},
		shrinkCol{Col: 4, Min: 4},
	)
	line := fitLine(out[0], 75)
	if len([]rune(line)) > 75 {
		t.Fatalf("wide %d %q", len([]rune(line)), line)
	}
	if out[0][3] != "" {
		t.Fatalf("path should drop, got %q", out[0][3])
	}
}
