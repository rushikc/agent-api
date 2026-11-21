package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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
