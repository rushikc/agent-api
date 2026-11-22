package core

import (
	"strings"
	"testing"
	"time"

	"github.com/rushikesh/devhub/internal/tmux"
)

func TestAttachUsesPerClientView(t *testing.T) {
	svc, fake := testService(t)
	svc.Cfg.Projects["doc-mate"] = t.TempDir()
	row, err := svc.NewActive("doc-mate", "v1")
	if err != nil {
		t.Fatal(err)
	}
	svc.Client = "A"
	if err := svc.Attach("doc-mate/v1"); err != nil {
		t.Fatal(err)
	}
	wantView := tmux.ViewSession("dh-doc-mate", "A")
	var grouped, selected, switchedA bool
	for _, c := range fake.Calls {
		if c.Op == "new-session" && c.Session == wantView && c.Target == "dh-doc-mate" {
			grouped = true
		}
		if c.Op == "select-window" && strings.HasPrefix(c.Target, wantView+":") {
			selected = true
		}
		if c.Op == "switch-client" {
			if c.Client == "B" {
				t.Fatalf("client B switched: %+v", c)
			}
			if c.Client == "A" && c.Target == wantView {
				switchedA = true
			}
		}
	}
	if !grouped {
		t.Fatalf("expected grouped view %s: %+v", wantView, fake.Calls)
	}
	if !selected {
		t.Fatalf("expected select-window on %s: %+v", wantView, fake.Calls)
	}
	if !switchedA {
		t.Fatalf("expected switch-client -c A -t %s: %+v", wantView, fake.Calls)
	}
	if row.TmuxTarget != "" && !strings.HasPrefix(row.TmuxTarget, "dh-doc-mate:") {
		t.Fatalf("registry target should stay on base: %s", row.TmuxTarget)
	}
}

func TestEnsureMainPerTab(t *testing.T) {
	svc, fake := testService(t)
	svc.Cfg.WithDir(t.TempDir())
	svc.Client = "/dev/ttys001"
	if err := svc.EnsureMain(); err != nil {
		t.Fatal(err)
	}
	svc.Client = "/dev/ttys002"
	if err := svc.EnsureMain(); err != nil {
		t.Fatal(err)
	}
	a := tmux.ViewSession(tmux.MainSession, "/dev/ttys001")
	b := tmux.ViewSession(tmux.MainSession, "/dev/ttys002")
	if a == b {
		t.Fatal("expected distinct main sessions")
	}
	var gotA, gotB, grouped bool
	for _, c := range fake.Calls {
		if c.Op == "new-session" && c.Session == a && c.Target == "" {
			gotA = true
		}
		if c.Op == "new-session" && c.Session == b && c.Target == "" {
			gotB = true
		}
		if c.Op == "new-session" && (c.Session == a || c.Session == b) && c.Target != "" {
			grouped = true
		}
	}
	if !gotA || !gotB {
		t.Fatalf("expected independent mains %s and %s: %+v", a, b, fake.Calls)
	}
	if grouped {
		t.Fatal("main-per-tab must not be grouped")
	}
	if _, ok := fake.Sessions[tmux.MainSession]; !ok {
		t.Fatal("hidden dh-main missing")
	}
}

func TestListIgnoresViews(t *testing.T) {
	svc, fake := testService(t)
	if _, err := svc.NewActive("krayon", "v1"); err != nil {
		t.Fatal(err)
	}
	svc.Client = "A"
	if err := svc.Attach("krayon/v1"); err != nil {
		t.Fatal(err)
	}
	panes, err := fake.ListPanes()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range panes {
		if tmux.IsView(p.Session) {
			t.Fatalf("list-panes returned view %s", p.Session)
		}
	}
	items, err := svc.List(true)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("list %d want 1", len(items))
	}
}

func TestReconcileCleansNumericStraysAndOldViews(t *testing.T) {
	svc, fake := testService(t)
	if _, err := svc.NewActive("krayon", "v1"); err != nil {
		t.Fatal(err)
	}
	fake.AddRawSession("6", false, time.Time{})
	fake.AddRawSession("7", true, time.Now())
	fake.AddRawSession("notes", false, time.Time{})
	fake.AddRawSession("dh-krayon~old", false, time.Now().Add(-2*time.Minute))
	fake.AddRawSession("dh-krayon~live", true, time.Now())
	if err := svc.Reconcile(); err != nil {
		t.Fatal(err)
	}
	if _, ok := fake.Sessions["6"]; ok {
		t.Fatal("unattached numeric stray should be removed")
	}
	if _, ok := fake.Sessions["7"]; ok {
		t.Fatal("attached numeric session should be removed")
	}
	if _, ok := fake.Sessions["notes"]; !ok {
		t.Fatal("non-numeric stray should stay")
	}
	if _, ok := fake.Sessions["dh-krayon~old"]; ok {
		t.Fatal("detached old view should be removed")
	}
	if _, ok := fake.Sessions["dh-krayon~live"]; !ok {
		t.Fatal("attached view should stay")
	}
}
