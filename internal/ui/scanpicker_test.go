package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/rushikesh/devhub/internal/config"
	"github.com/rushikesh/devhub/internal/core"
	"github.com/rushikesh/devhub/internal/scan"
)

func TestScanPickerToggleApplyDiff(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Default().WithDir(dir)
	cfg.Projects = map[string]string{"keep": "/tmp/keep", "gone": "/tmp/gone"}
	svc := &core.Service{Cfg: cfg}
	res := &scan.Result{Repos: []scan.Repo{
		{Name: "keep", Path: "/tmp/keep", Registered: true, RegisteredName: "keep"},
		{Name: "gone", Path: "/tmp/gone", Registered: true, RegisteredName: "gone"},
		{Name: "new", Path: "/tmp/new"},
		{Name: "clash", Path: "/tmp/clash"},
	}}
	m := newScanModel(svc, res, 0, false)
	// uncheck gone, check new
	for i := range m.rows {
		switch m.rows[i].Repo.Name {
		case "gone":
			m.rows[i].Checked = false
		case "new":
			m.rows[i].Checked = true
		case "clash":
			m.rows[i].Checked = true
			m.rows[i].AddName = "keep" // clash with registered
		}
	}
	d := m.applyDiff()
	if len(d.Removes) != 1 || d.Removes[0] != "gone" {
		t.Fatalf("removes %+v", d.Removes)
	}
	if len(d.Adds) != 2 {
		t.Fatalf("adds %+v", d.Adds)
	}
	names := map[string]string{}
	for _, a := range d.Adds {
		names[a.Path] = a.Name
	}
	if names["/tmp/new"] != "new" {
		t.Fatalf("new name %v", names)
	}
	if names["/tmp/clash"] != "keep-2" {
		t.Fatalf("clash suffix %v", names)
	}
}

func TestScanPickerRenameDiff(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Default().WithDir(dir)
	cfg.Projects = map[string]string{"old": "/tmp/old"}
	svc := &core.Service{Cfg: cfg}
	res := &scan.Result{Repos: []scan.Repo{
		{Name: "old", Path: "/tmp/old", Registered: true, RegisteredName: "old"},
	}}
	m := newScanModel(svc, res, 0, false)
	m.rows[0].AddName = "fresh"
	d := m.applyDiff()
	if len(d.Renames) != 1 || d.Renames[0].Old != "old" || d.Renames[0].New != "fresh" {
		t.Fatalf("%+v", d)
	}
}

func TestScanPickerFilterSortTab(t *testing.T) {
	cfg := config.Default()
	svc := &core.Service{Cfg: cfg}
	res := &scan.Result{Repos: []scan.Repo{
		{Name: "zeta", Path: "/z/zeta", LastActivity: time.Now().Add(-time.Hour), Registered: true, RegisteredName: "zeta"},
		{Name: "alpha", Path: "/a/alpha", LastActivity: time.Now()},
	}}
	m := newScanModel(svc, res, time.Minute, true)
	m.filter = "alp"
	vis := m.visible()
	if len(vis) != 1 || m.rows[vis[0]].Repo.Name != "alpha" {
		t.Fatalf("filter %v", vis)
	}
	m.filter = ""
	m.tab = scanTabAdded
	vis = m.visible()
	if len(vis) != 1 || m.rows[vis[0]].Repo.Name != "zeta" {
		t.Fatalf("tab added %v", vis)
	}
	m.tab = scanTabNotAdded
	vis = m.visible()
	if len(vis) != 1 || m.rows[vis[0]].Repo.Name != "alpha" {
		t.Fatalf("tab not %v", vis)
	}
	m.tab = scanTabAll
	m.sort = scanSortPath
	m.applySort()
	if m.rows[0].Repo.Name != "alpha" {
		t.Fatalf("sort path %s", m.rows[0].Repo.Name)
	}
	m.sort = scanSortActivity
	m.applySort()
	if m.rows[0].Repo.Name != "alpha" {
		t.Fatalf("sort activity %s", m.rows[0].Repo.Name)
	}
	m.toggleAllVisible()
	if !m.rows[0].Checked || !m.rows[1].Checked {
		t.Fatal("toggle all")
	}
}

func TestFuzzyMatch(t *testing.T) {
	if !fuzzyMatch("agt", "agent-api") {
		t.Fatal("subsequence")
	}
	if fuzzyMatch("xyz", "agent") {
		t.Fatal("should miss")
	}
}

func TestScanTabFitsPopupAndKeepsCursor(t *testing.T) {
	sizes := [][2]int{{126, 27}, {100, 27}, {80, 20}, {143, 37}}
	for _, sz := range sizes {
		w, h := sz[0], sz[1]
		t.Run(fmt.Sprintf("%dx%d", w, h), func(t *testing.T) {
			m, svc, _ := testPanel(t)
			repos := []scan.Repo{{
				Name: "firebase-gmail-kickstart", Path: "/Users/rushi/Desktop/Projects/firebase-gmail-kickstart",
				Branch: "feature/static-demo-page-v2", Stack: []string{"node"},
			}}
			for i := 0; i < 30; i++ {
				repos = append(repos, scan.Repo{
					Name: fmt.Sprintf("repo-%02d", i), Path: fmt.Sprintf("/tmp/repo-%02d", i),
					Branch: "main", Stack: []string{"go"},
				})
			}
			m.scan = newScanModel(svc, &scan.Result{Repos: repos}, 0, false)
			m.scan.chrome = 1
			m.tab = panelTabScan
			next, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: h})
			m = next.(panelModel)
			assertScanView(t, m, w, h)

			vis := m.scan.visible()
			downs := []int{1, 5, 25, len(vis) - 1}
			prev := 0
			for _, n := range downs {
				for i := prev; i < n; i++ {
					m, _ = applyKey(m, tea.KeyMsg{Type: tea.KeyDown})
				}
				prev = n
				assertScanView(t, m, w, h)
				want := m.scan.rows[m.scan.visible()[m.scan.cursor]].AddName
				line := cursorLine(m.View())
				if line == "" {
					t.Fatalf("after Down %d: no cursor row in\n%s", n, stripANSI(m.View()))
				}
				pre := want
				if len(pre) > 8 {
					pre = pre[:8]
				}
				if !strings.Contains(line, want) && !strings.Contains(line, pre) {
					t.Fatalf("after Down %d cursor %q not in %q", n, want, line)
				}
			}
		})
	}
}

func assertScanView(t *testing.T, m panelModel, w, h int) {
	t.Helper()
	view := m.View()
	lines := strings.Split(view, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) > h {
		t.Fatalf("height %d lines want <= %d\n%s", len(lines), h, stripANSI(view))
	}
	for i, line := range lines {
		if ansi.StringWidth(line) > w {
			t.Fatalf("line %d width %d > %d %q", i, ansi.StringWidth(line), w, stripANSI(line))
		}
	}
	first := stripANSI(lines[0])
	if !strings.Contains(first, "devhub") || !strings.Contains(first, "[scan]") {
		t.Fatalf("first line not tab bar: %q", first)
	}
	if cursorLine(view) == "" {
		t.Fatalf("missing cursor row\n%s", stripANSI(view))
	}
}

func cursorLine(view string) string {
	for _, line := range strings.Split(stripANSI(view), "\n") {
		trim := strings.TrimLeft(line, " ")
		if strings.HasPrefix(trim, ">") {
			return line
		}
	}
	return ""
}
