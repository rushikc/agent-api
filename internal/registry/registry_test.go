package registry

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rushikesh/devhub/internal/tmux"

	_ "modernc.org/sqlite"
)

func tempDB(t *testing.T) *DB {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "devhub.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestInsertAndList(t *testing.T) {
	db := tempDB(t)
	id, err := db.Insert(Session{
		Project:    "krayon",
		Name:       "v1",
		Kind:       KindActive,
		Command:    "",
		Cwd:        "/tmp",
		TmuxTarget: "dh-krayon:v1",
		PanePID:    42,
		Status:     StatusRunning,
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := db.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "v1" || got.Project != "krayon" || got.PanePID != 42 {
		t.Fatalf("%+v", got)
	}
	all, err := db.List(false)
	if err != nil || len(all) != 1 {
		t.Fatalf("%v %#v", err, all)
	}
}

func TestUniqueProjectName(t *testing.T) {
	db := tempDB(t)
	s := Session{Project: "krayon", Name: "v1", Kind: KindActive, Status: StatusRunning}
	if _, err := db.Insert(s); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Insert(s); err == nil {
		t.Fatal("expected unique constraint")
	}
	s.Name = "v2"
	if _, err := db.Insert(s); err != nil {
		t.Fatal(err)
	}
}

func TestReconcile(t *testing.T) {
	db := tempDB(t)
	running := Session{Project: "krayon", Name: "v1", Kind: KindActive, TmuxTarget: "dh-krayon:v1", PanePID: 11, Status: StatusRunning}
	dead := Session{Project: "krayon", Name: "dev", Kind: KindShadow, TmuxTarget: "dh-shadow-krayon:dev", PanePID: 22, Status: StatusRunning}
	missing := Session{Project: "krayon", Name: "v2", Kind: KindActive, TmuxTarget: "dh-krayon:v2", PanePID: 33, Status: StatusRunning}
	for _, s := range []Session{running, dead, missing} {
		if _, err := db.Insert(s); err != nil {
			t.Fatal(err)
		}
	}

	panes := []tmux.Pane{
		{Session: "dh-krayon", Window: "v1", PID: 111, Target: "dh-krayon:v1"},
		{Session: "dh-shadow-krayon", Window: "dev", PID: 0, Dead: true, DeadStatus: 7, Target: "dh-shadow-krayon:dev"},
	}
	if err := db.Reconcile(panes); err != nil {
		t.Fatal(err)
	}

	v1, err := db.GetByProjectName("krayon", "v1")
	if err != nil {
		t.Fatal(err)
	}
	if v1.Status != StatusRunning || v1.PanePID != 111 {
		t.Fatalf("running pane: %+v", v1)
	}

	dev, err := db.GetByProjectName("krayon", "dev")
	if err != nil {
		t.Fatal(err)
	}
	if dev.Status != StatusExited || dev.ExitCode == nil || *dev.ExitCode != 7 {
		t.Fatalf("dead pane: %+v", dev)
	}

	v2, err := db.GetByProjectName("krayon", "v2")
	if err != nil {
		t.Fatal(err)
	}
	if v2.Status != StatusStopped {
		t.Fatalf("missing pane should be stopped: %+v", v2)
	}
	if v2.StoppedAt == nil {
		t.Fatal("stopped_at unset on reconcile")
	}
	if v1.StoppedAt != nil {
		t.Fatal("running should not have stopped_at")
	}
	if dev.StoppedAt == nil {
		t.Fatal("exited stopped_at unset")
	}
}

func TestReconcileKeepsStopped(t *testing.T) {
	db := tempDB(t)
	if _, err := db.Insert(Session{Project: "krayon", Name: "web", Kind: KindShadow, Status: StatusStopped, TmuxTarget: "dh-shadow-krayon:@9"}); err != nil {
		t.Fatal(err)
	}
	if err := db.Reconcile(nil); err != nil {
		t.Fatal(err)
	}
	s, _ := db.GetByProjectName("krayon", "web")
	if s.Status != StatusStopped {
		t.Fatalf("stopped flipped to %s", s.Status)
	}
}

func TestReconcileFakeTmux(t *testing.T) {
	db := tempDB(t)
	fake := tmux.NewFake()
	if err := fake.NewSession(tmux.SessionOpts{Name: "dh-krayon", Window: "v1", Cwd: "/tmp"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Insert(Session{Project: "krayon", Name: "v1", Kind: KindActive, TmuxTarget: "dh-krayon:v1", Status: StatusRunning}); err != nil {
		t.Fatal(err)
	}
	panes, err := fake.ListPanes()
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Reconcile(panes); err != nil {
		t.Fatal(err)
	}
	s, _ := db.GetByProjectName("krayon", "v1")
	if s.Status != StatusRunning || s.PanePID == 0 {
		t.Fatalf("%+v", s)
	}
	fake.MarkDead("dh-krayon:v1", 1)
	panes, _ = fake.ListPanes()
	if err := db.Reconcile(panes); err != nil {
		t.Fatal(err)
	}
	s, _ = db.GetByProjectName("krayon", "v1")
	if s.Status != StatusExited || s.ExitCode == nil || *s.ExitCode != 1 {
		t.Fatalf("%+v", s)
	}
	if s.StoppedAt == nil {
		t.Fatal("exited stopped_at unset")
	}
}

func TestSecretNamesNeverStoreValues(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "devhub.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	secret := "supersecret-value-xyz"
	if err := db.PutSecretName("api"); err != nil {
		t.Fatal(err)
	}
	names, err := db.ListSecretNames()
	if err != nil || len(names) != 1 || names[0] != "api" {
		t.Fatalf("%v %v", names, err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), secret) {
		t.Fatal("value in db")
	}
	if err := db.DeleteSecretName("api"); err != nil {
		t.Fatal(err)
	}
	names, _ = db.ListSecretNames()
	if len(names) != 0 {
		t.Fatalf("%v", names)
	}
}

func TestTouchTargetAndMatch(t *testing.T) {
	db := tempDB(t)
	s := Session{Project: "doc-mate", Name: "v1", Kind: KindActive, TmuxTarget: "dh-doc-mate:@2", Status: StatusRunning, LastUsedAt: 10}
	id, err := db.Insert(s)
	if err != nil {
		t.Fatal(err)
	}
	got, err := db.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	if got.LastUsedAt != 10 {
		t.Fatalf("last_used_at %d", got.LastUsedAt)
	}
	if !MatchTmuxTarget(got, "dh-doc-mate:@2") {
		t.Fatal("exact target")
	}
	if !MatchTmuxTarget(got, "dh-doc-mate~A:@2") {
		t.Fatal("view target should match base")
	}
	if err := db.TouchTarget("dh-doc-mate:@2"); err != nil {
		t.Fatal(err)
	}
	got, err = db.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	if got.LastUsedAt <= 10 {
		t.Fatalf("touch did not update: %d", got.LastUsedAt)
	}
	if err := db.TouchTarget("dh-missing:@1"); err != nil {
		t.Fatal(err)
	}
}

func TestStoppedAtBackfill(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "devhub.db")
	sqldb, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = sqldb.Exec(`
CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY);
INSERT INTO schema_migrations(version) VALUES (7);
CREATE TABLE sessions (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  project TEXT NOT NULL,
  name TEXT NOT NULL,
  kind TEXT NOT NULL,
  command TEXT,
  cwd TEXT,
  tmux_target TEXT,
  pane_pid INTEGER,
  created_at DATETIME NOT NULL,
  status TEXT NOT NULL,
  exit_code INTEGER,
  restart_count INTEGER NOT NULL DEFAULT 0,
  port INTEGER,
  argv TEXT,
  restart TEXT,
  last_used_at INTEGER NOT NULL DEFAULT 0,
  UNIQUE(project, name)
);
INSERT INTO sessions (project, name, kind, command, cwd, tmux_target, pane_pid, created_at, status, restart_count, last_used_at)
VALUES ('krayon','v1','active','','/tmp','dh-krayon:v1',1,'2020-01-01T00:00:00Z','running',0,1);
INSERT INTO sessions (project, name, kind, command, cwd, tmux_target, pane_pid, created_at, status, restart_count, last_used_at)
VALUES ('krayon','web','shadow','','/tmp','dh-shadow-krayon:web',0,'2020-01-01T00:00:00Z','stopped',0,1);
`)
	if err != nil {
		t.Fatal(err)
	}
	if err := sqldb.Close(); err != nil {
		t.Fatal(err)
	}
	before := time.Now().Unix()
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	after := time.Now().Unix()
	run, err := db.GetByProjectName("krayon", "v1")
	if err != nil {
		t.Fatal(err)
	}
	if run.StoppedAt != nil {
		t.Fatalf("running stopped_at %v", run.StoppedAt)
	}
	web, err := db.GetByProjectName("krayon", "web")
	if err != nil {
		t.Fatal(err)
	}
	if web.StoppedAt == nil {
		t.Fatal("backfill missed stopped row")
	}
	if *web.StoppedAt < before-1 || *web.StoppedAt > after+1 {
		t.Fatalf("stopped_at %d not around migration %d-%d", *web.StoppedAt, before, after)
	}
}
