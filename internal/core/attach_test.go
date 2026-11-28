package core

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rushikesh/devhub/internal/registry"
)

func TestAttachRecreatesMissingTarget(t *testing.T) {
	svc, fake := testService(t)
	oldCwd := filepath.Join(t.TempDir(), "old")
	if err := os.MkdirAll(oldCwd, 0o755); err != nil {
		t.Fatal(err)
	}
	id, err := svc.DB.Insert(registry.Session{
		Project: "krayon", Name: "v1", Kind: registry.KindActive,
		Cwd: oldCwd, TmuxTarget: "dh-krayon:v1", Status: registry.StatusStopped,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Attach("krayon/v1"); err != nil {
		t.Fatal(err)
	}
	wantCwd, _ := filepath.EvalSymlinks(svc.Cfg.Projects["krayon"])
	var createdCwd string
	var switched bool
	for _, c := range fake.Calls {
		if c.Op == "new-session" && c.Session == "dh-krayon" {
			createdCwd = c.Cwd
		}
		if c.Op == "switch-client" {
			switched = true
		}
	}
	gotCwd, _ := filepath.EvalSymlinks(createdCwd)
	if gotCwd != wantCwd {
		t.Fatalf("recreated cwd %q want config path %q (not stale %q)", createdCwd, wantCwd, oldCwd)
	}
	if !switched {
		t.Fatal("expected switch-client")
	}
	row, _ := svc.DB.Get(id)
	if row.Status != registry.StatusRunning {
		t.Fatalf("status %s", row.Status)
	}
	if row.StoppedAt != nil {
		t.Fatalf("stopped_at still set: %v", row.StoppedAt)
	}
}

func TestMoveProjectUpdatesSessionCwd(t *testing.T) {
	svc, _ := testService(t)
	cfgDir := t.TempDir()
	svc.Cfg.WithDir(cfgDir)
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	if _, err := svc.NewActive("krayon", "v1"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.DB.Insert(registry.Session{
		Project: "krayon", Name: "web", Kind: registry.KindShadow,
		Cwd: "/stale", Status: registry.StatusStopped,
	}); err != nil {
		t.Fatal(err)
	}
	if err := svc.MoveProject("krayon", dest); err != nil {
		t.Fatal(err)
	}
	rows, _ := svc.DB.List(true)
	for _, r := range rows {
		if r.Project != "krayon" {
			continue
		}
		want, _ := filepath.EvalSymlinks(dest)
		got, _ := filepath.EvalSymlinks(r.Cwd)
		if got != want {
			t.Fatalf("session %s cwd %q want %q", r.Name, r.Cwd, dest)
		}
	}
}

func TestReconcileMarksGoneTargetsStopped(t *testing.T) {
	svc, fake := testService(t)
	row, err := svc.NewActive("krayon", "v1")
	if err != nil {
		t.Fatal(err)
	}
	if err := fake.KillWindow(row.TmuxTarget); err != nil {
		t.Fatal(err)
	}
	if err := svc.Reconcile(); err != nil {
		t.Fatal(err)
	}
	got, err := svc.DB.Get(row.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != registry.StatusStopped {
		t.Fatalf("status %s want stopped", got.Status)
	}
	if got.StoppedAt == nil {
		t.Fatal("stopped_at unset")
	}
	all, _ := svc.List(true)
	var found bool
	for _, it := range all {
		if it.Session.ID == row.ID {
			found = true
		}
	}
	if !found {
		t.Fatal("row was deleted")
	}
}

func TestSwitchProjectCreatesV1(t *testing.T) {
	svc, fake := testService(t)
	if err := svc.SwitchProject("krayon"); err != nil {
		t.Fatal(err)
	}
	var hasV1 bool
	for _, c := range fake.Calls {
		if (c.Op == "new-session" || c.Op == "new-window") && c.Window == "v1" {
			hasV1 = true
		}
	}
	if !hasV1 {
		t.Fatalf("expected v1 window: %+v", fake.Calls)
	}
	if _, err := svc.DB.GetByProjectName("krayon", "v1"); err != nil {
		t.Fatal(err)
	}
}
