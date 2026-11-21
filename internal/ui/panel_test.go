package ui

import (
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/rushikesh/devhub/internal/config"
	"github.com/rushikesh/devhub/internal/core"
	"github.com/rushikesh/devhub/internal/monitor"
	"github.com/rushikesh/devhub/internal/registry"
	"github.com/rushikesh/devhub/internal/tmux"
)

func testPanel(t *testing.T) (panelModel, *core.Service, *tmux.Fake) {
	t.Helper()
	db, err := registry.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	fake := tmux.NewFake()
	cfg := config.Default().WithDir(t.TempDir())
	proj := t.TempDir()
	cfg.Projects = map[string]string{"doc-mate": proj, "other": t.TempDir()}
	svc := &core.Service{Cfg: cfg, Tmux: fake, DB: db, Sampler: monitor.NewSampler(nil)}
	m, err := newPanel(svc)
	if err != nil {
		t.Fatal(err)
	}
	return m, svc, fake
}

func applyKey(m panelModel, msg tea.KeyMsg) (panelModel, tea.Cmd) {
	next, cmd := m.Update(msg)
	return next.(panelModel), cmd
}

func TestPanelEnterProjectCreatesNewSession(t *testing.T) {
	m, svc, fake := testPanel(t)
	if _, err := svc.NewActive("doc-mate", ""); err != nil {
		t.Fatal(err)
	}
	if err := m.reloadSessions(); err != nil {
		t.Fatal(err)
	}
	m.tab = panelTabProjects
	m.cursor = 0
	for i, n := range m.pFiltered {
		if n == "doc-mate" {
			m.cursor = i
		}
	}
	before := len(fake.Calls)
	m, cmd := applyKey(m, tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("expected quit")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("expected tea.Quit")
	}
	var createdV2, switched bool
	for _, c := range fake.Calls[before:] {
		if (c.Op == "new-session" || c.Op == "new-window") && c.Window == "v2" {
			createdV2 = true
		}
		if (c.Op == "new-session" || c.Op == "new-window") && c.Window == "v1" {
			t.Fatalf("should not recreate v1: %+v", fake.Calls[before:])
		}
		if c.Op == "switch-client" {
			switched = true
		}
	}
	if !createdV2 {
		t.Fatalf("expected v2 create: %+v", fake.Calls[before:])
	}
	if !switched {
		t.Fatal("expected attach")
	}
	if _, err := svc.DB.GetByProjectName("doc-mate", "v2"); err != nil {
		t.Fatal(err)
	}
}

func TestPanelEnterSessionAttaches(t *testing.T) {
	m, svc, fake := testPanel(t)
	if _, err := svc.NewActive("doc-mate", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.NewActive("doc-mate", ""); err != nil {
		t.Fatal(err)
	}
	if err := m.reloadSessions(); err != nil {
		t.Fatal(err)
	}
	m.tab = panelTabSessions
	m.cursor = 0
	beforeNew := 0
	for _, c := range fake.Calls {
		if c.Op == "new-session" || c.Op == "new-window" {
			beforeNew++
		}
	}
	m, cmd := applyKey(m, tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("expected quit")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("expected tea.Quit")
	}
	afterNew := 0
	switched := false
	for _, c := range fake.Calls {
		if c.Op == "new-session" || c.Op == "new-window" {
			afterNew++
		}
		if c.Op == "switch-client" {
			switched = true
		}
	}
	if afterNew != beforeNew {
		t.Fatalf("attach should not create: before %d after %d", beforeNew, afterNew)
	}
	if !switched {
		t.Fatal("expected switch-client")
	}
}

func TestPanelProjectCountRender(t *testing.T) {
	m, svc, _ := testPanel(t)
	if _, err := svc.NewActive("doc-mate", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.NewActive("doc-mate", ""); err != nil {
		t.Fatal(err)
	}
	if err := m.reloadSessions(); err != nil {
		t.Fatal(err)
	}
	m.tab = panelTabProjects
	view := m.View()
	if !strings.Contains(view, "doc-mate (2)") {
		t.Fatalf("missing count in %q", view)
	}
	if !strings.Contains(view, "other") || !strings.Contains(view, "(0)") {
		t.Fatalf("missing zero count in %q", view)
	}
}

func TestPanelArrowsCycleTabs(t *testing.T) {
	m, _, _ := testPanel(t)
	m.filter = "keep"
	m.cursor = 2
	m, _ = applyKey(m, tea.KeyMsg{Type: tea.KeyRight})
	if m.tab != panelTabProjects || m.cursor != 0 || m.filter != "" {
		t.Fatalf("right %+v cursor=%d filter=%q", m.tab, m.cursor, m.filter)
	}
	m, _ = applyKey(m, tea.KeyMsg{Type: tea.KeyRight})
	if m.tab != panelTabScan {
		t.Fatalf("tab %d", m.tab)
	}
	m, _ = applyKey(m, tea.KeyMsg{Type: tea.KeyRight})
	if m.tab != panelTabActions {
		t.Fatalf("tab %d", m.tab)
	}
	m, _ = applyKey(m, tea.KeyMsg{Type: tea.KeyRight})
	if m.tab != panelTabSessions {
		t.Fatalf("wrap right tab %d", m.tab)
	}
	m, _ = applyKey(m, tea.KeyMsg{Type: tea.KeyLeft})
	if m.tab != panelTabActions {
		t.Fatalf("wrap left tab %d", m.tab)
	}
}

func TestPanelArrowsIgnoredWhenChildOrConfirm(t *testing.T) {
	m, _, _ := testPanel(t)
	m.tab = panelTabSessions
	m.child = janitorModel{svc: m.svc}
	m, _ = applyKey(m, tea.KeyMsg{Type: tea.KeyRight})
	if m.tab != panelTabSessions {
		t.Fatalf("child stole panel tab: %d", m.tab)
	}
	m.child = nil
	m.confirm = "session:doc-mate/v1"
	m, _ = applyKey(m, tea.KeyMsg{Type: tea.KeyLeft})
	if m.tab != panelTabSessions || m.confirm == "" {
		t.Fatalf("confirm should keep tab: tab=%d confirm=%q", m.tab, m.confirm)
	}
}

func TestPanelTypedLettersFilter(t *testing.T) {
	m, _, _ := testPanel(t)
	m.tab = panelTabProjects
	m, _ = applyKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'p'}})
	if m.filter != "p" || m.tab != panelTabProjects {
		t.Fatalf("filter %q tab %d", m.filter, m.tab)
	}
	m, _ = applyKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
	if m.filter != "ph" || m.tab != panelTabProjects {
		t.Fatalf("h should type when filter set: %q tab %d", m.filter, m.tab)
	}
	m, _ = applyKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
	if m.filter != "phl" || m.tab != panelTabProjects {
		t.Fatalf("l should type when filter set: %q tab %d", m.filter, m.tab)
	}
}

func TestPanelHLSwitchWhenFilterEmpty(t *testing.T) {
	m, _, _ := testPanel(t)
	m, _ = applyKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
	if m.tab != panelTabProjects {
		t.Fatalf("l with empty filter: %d", m.tab)
	}
	m, _ = applyKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
	if m.tab != panelTabSessions {
		t.Fatalf("h with empty filter: %d", m.tab)
	}
}

