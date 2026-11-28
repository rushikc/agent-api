package core

import (
	"testing"
	"time"

	"github.com/rushikesh/devhub/internal/registry"
)

func TestStopSetsStoppedAt(t *testing.T) {
	svc, _ := testService(t)
	row, err := svc.NewActive("krayon", "v1")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Stop("krayon/v1"); err != nil {
		t.Fatal(err)
	}
	got, err := svc.DB.Get(row.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != registry.StatusStopped || got.StoppedAt == nil {
		t.Fatalf("%+v", got)
	}
}

func TestPruneStoppedTTL(t *testing.T) {
	svc, _ := testService(t)
	now := time.Unix(1_700_000_000, 0)
	old := now.Add(-25 * time.Hour).Unix()
	recent := now.Add(-23 * time.Hour).Unix()
	insert := func(name string, st registry.Status, stopped *int64) int64 {
		t.Helper()
		id, err := svc.DB.Insert(registry.Session{
			Project: "krayon", Name: name, Kind: registry.KindActive,
			Cwd: svc.Cfg.Projects["krayon"], Status: st, StoppedAt: stopped,
		})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	oldID := insert("old", registry.StatusStopped, &old)
	recentID := insert("recent", registry.StatusStopped, &recent)
	runID := insert("run", registry.StatusRunning, nil)

	pruned, err := svc.PruneStopped(now)
	if err != nil {
		t.Fatal(err)
	}
	if len(pruned) != 1 || pruned[0].Name != "old" {
		t.Fatalf("pruned %+v", pruned)
	}
	if _, err := svc.DB.Get(oldID); err == nil {
		t.Fatal("old row still present")
	}
	if _, err := svc.DB.Get(recentID); err != nil {
		t.Fatal("recent should remain")
	}
	if _, err := svc.DB.Get(runID); err != nil {
		t.Fatal("running should remain")
	}
}

func TestPruneStoppedTTLZero(t *testing.T) {
	svc, _ := testService(t)
	svc.Cfg.StoppedTTL = "0"
	now := time.Unix(1_700_000_000, 0)
	old := now.Add(-25 * time.Hour).Unix()
	id, err := svc.DB.Insert(registry.Session{
		Project: "krayon", Name: "old", Kind: registry.KindActive,
		Cwd: svc.Cfg.Projects["krayon"], Status: registry.StatusStopped, StoppedAt: &old,
	})
	if err != nil {
		t.Fatal(err)
	}
	pruned, err := svc.PruneStopped(now)
	if err != nil {
		t.Fatal(err)
	}
	if len(pruned) != 0 {
		t.Fatalf("%+v", pruned)
	}
	if _, err := svc.DB.Get(id); err != nil {
		t.Fatal("ttl 0 must keep row")
	}
}

func TestPruneStoppedNowDryRun(t *testing.T) {
	svc, _ := testService(t)
	id, err := svc.DB.Insert(registry.Session{
		Project: "krayon", Name: "old", Kind: registry.KindActive,
		Cwd: svc.Cfg.Projects["krayon"], Status: registry.StatusStopped,
	})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := svc.PruneStoppedNow(true)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Name != "old" {
		t.Fatalf("%+v", rows)
	}
	if _, err := svc.DB.Get(id); err != nil {
		t.Fatal("dry-run deleted row")
	}
}
