package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rushikesh/devhub/internal/config"
	"github.com/rushikesh/devhub/internal/registry"
)

func TestParsePanelFlags(t *testing.T) {
	from, client, err := parsePanelFlags(nil)
	if err != nil {
		t.Fatal(err)
	}
	if from != "" || client != "" {
		t.Fatalf("no flags: from=%q client=%q", from, client)
	}

	from, client, err = parsePanelFlags([]string{"--from", "dh-main:@5"})
	if err != nil {
		t.Fatal(err)
	}
	if from != "dh-main:@5" || client != "" {
		t.Fatalf("only from: from=%q client=%q", from, client)
	}

	from, client, err = parsePanelFlags([]string{"--from", "dh-main:@5", "--client", "/dev/ttys000"})
	if err != nil {
		t.Fatal(err)
	}
	if from != "dh-main:@5" || client != "/dev/ttys000" {
		t.Fatalf("both: from=%q client=%q", from, client)
	}
}

func TestAppendPanelLog(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "logs", "panel.log")
	appendPanelLog(path, "flag needs an argument: --from")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "flag needs an argument: --from") {
		t.Fatalf("log: %s", b)
	}
}

func TestHoldPanelFailureSkipsWaitWithoutTMUX(t *testing.T) {
	t.Setenv("TMUX", "")
	t.Setenv("HOME", t.TempDir())
	holdPanelFailure(os.ErrInvalid)
}

func TestTouchNoArgsNeverFails(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("TMUX", "")
	cmd := newTouchCmd()
	cmd.SetArgs(nil)
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
}

func TestTouchMapsViewTarget(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("TMUX", "")
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	db, err := registry.Open(cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	id, err := db.Insert(registry.Session{
		Project: "doc-mate", Name: "v1", Kind: registry.KindActive,
		TmuxTarget: "dh-doc-mate:@2", Status: registry.StatusRunning, LastUsedAt: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	runTouch([]string{"dh-doc-mate~A:@2"})
	got, err := db.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	if got.LastUsedAt <= 10 {
		t.Fatalf("touch did not map view to base: %d", got.LastUsedAt)
	}
	before := got.LastUsedAt
	runTouch([]string{"dh-main~A:@1"})
	got, err = db.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	if got.LastUsedAt != before {
		t.Fatal("main tab touch should be ignored")
	}
}
