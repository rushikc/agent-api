package ui

import (
	"os"
	"path/filepath"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/rushikesh/devhub/internal/profile"
)

func TestUpdownClearsErrOnMove(t *testing.T) {
	m, _, _ := testPanel(t)
	u := updownModel{svc: m.svc}
	u.refresh()
	if len(u.profiles) < 2 {
		t.Fatalf("need 2 profiles, got %d", len(u.profiles))
	}
	u.err = "boom"
	u.log = "kept"
	next, _ := u.Update(tea.KeyMsg{Type: tea.KeyDown})
	u = next.(updownModel)
	if u.err != "" || u.log != "" {
		t.Fatalf("err=%q log=%q", u.err, u.log)
	}
}

func TestUpdownInitWritesStarter(t *testing.T) {
	m, svc, _ := testPanel(t)
	dir := svc.Cfg.Projects["doc-mate"]
	u := updownModel{svc: svc}
	u.refresh()
	for i, p := range u.profiles {
		if p.Name == "doc-mate" {
			u.cursor = i
		}
	}
	next, _ := u.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'i'}})
	u = next.(updownModel)
	if u.log != "wrote devhub.yaml, edit services then press enter" {
		t.Fatalf("log %q err %q", u.log, u.err)
	}
	if _, err := os.Stat(filepath.Join(dir, "devhub.yaml")); err != nil {
		t.Fatal(err)
	}
	_, err := profile.Init(dir, svc.Cfg)
	if err == nil {
		t.Fatal("expected no overwrite")
	}
	_ = m
}
