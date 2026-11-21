package core

import (
	"path/filepath"
	"testing"

	"github.com/rushikesh/devhub/internal/config"
	"github.com/rushikesh/devhub/internal/monitor"
	"github.com/rushikesh/devhub/internal/registry"
	"github.com/rushikesh/devhub/internal/tmux"
)

func testService(t *testing.T) (*Service, *tmux.Fake) {
	t.Helper()
	db, err := registry.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	fake := tmux.NewFake()
	cfg := config.Default()
	cfg.Projects = map[string]string{"krayon": t.TempDir()}
	return &Service{Cfg: cfg, Tmux: fake, DB: db, Sampler: monitor.NewSampler(nil)}, fake
}

type listProc struct {
	rss map[int32]uint64
}

func (f listProc) Children(pid int32) ([]int32, error) { return nil, nil }
func (f listProc) CPUTimes(pid int32) (float64, error) {
	if _, ok := f.rss[pid]; !ok {
		return 0, osErr("missing")
	}
	return 1, nil
}
func (f listProc) RSS(pid int32) (uint64, error) {
	v, ok := f.rss[pid]
	if !ok {
		return 0, osErr("missing")
	}
	return v, nil
}
func (f listProc) StartTime(pid int32) (int64, error) { return 1, nil }

type osErr string

func (e osErr) Error() string { return string(e) }

func TestListRefreshesZeroPanePID(t *testing.T) {
	svc, fake := testService(t)
	s, err := svc.NewActive("krayon", "v1")
	if err != nil {
		t.Fatal(err)
	}
	s.PanePID = 0
	if err := svc.DB.Update(s); err != nil {
		t.Fatal(err)
	}
	panes, err := fake.ListPanes()
	if err != nil || len(panes) == 0 {
		t.Fatalf("panes %v %v", panes, err)
	}
	pid := int32(panes[0].PID)
	svc.Sampler = monitor.NewSampler(listProc{rss: map[int32]uint64{pid: 4096}})
	views, err := svc.List(true)
	if err != nil {
		t.Fatal(err)
	}
	if len(views) != 1 {
		t.Fatalf("%d", len(views))
	}
	if views[0].Session.PanePID != int(pid) {
		t.Fatalf("pane pid %d want %d", views[0].Session.PanePID, pid)
	}
	if views[0].RSSBytes != 4096 {
		t.Fatalf("rss %d", views[0].RSSBytes)
	}
	if len(views[0].PIDs) == 0 {
		t.Fatal("empty pids")
	}
}

func TestNewActiveAndKill(t *testing.T) {
	svc, fake := testService(t)
	s, err := svc.NewActive("krayon", "")
	if err != nil {
		t.Fatal(err)
	}
	if s.Name != "v1" || s.Kind != registry.KindActive {
		t.Fatalf("%+v", s)
	}
	s2, err := svc.NewActive("krayon", "")
	if err != nil {
		t.Fatal(err)
	}
	if s2.Name != "v2" {
		t.Fatalf("expected v2 got %s", s2.Name)
	}
	if err := svc.Kill("v1"); err != nil {
		t.Fatal(err)
	}
	got, _ := svc.Lookup("v1")
	if got.Status != registry.StatusExited {
		t.Fatalf("%+v", got)
	}
	if err := svc.Reconcile(); err != nil {
		t.Fatal(err)
	}
	_ = fake
}

func TestLookupAmbiguous(t *testing.T) {
	svc, _ := testService(t)
	svc.Cfg.Projects["other"] = t.TempDir()
	if _, err := svc.NewActive("krayon", "api"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.NewActive("other", "api"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Lookup("api"); err == nil {
		t.Fatal("expected ambiguous")
	}
	got, err := svc.Lookup("krayon/api")
	if err != nil || got.Project != "krayon" {
		t.Fatal(err, got)
	}
}
