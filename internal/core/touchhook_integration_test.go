package core

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rushikesh/devhub/internal/config"
)

// TestTouchHookPassesTouchArg guards against run-shell dropping "touch": tmux's
// run-shell executes only its first argument, so a split command made every
// session change run bare devhub, which switched the client back to dh-main
// and re-fired the hook in a loop.
func TestTouchHookPassesTouchArg(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "args.txt")
	stub := filepath.Join(dir, "dev hub stub") // space in path exercises quoting
	script := fmt.Sprintf("#!/bin/sh\necho \"argc=$# $*\" >> '%s'\n", argsFile)
	if err := os.WriteFile(stub, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	conf := filepath.Join(dir, "tmux.conf")
	if err := os.WriteFile(conf, []byte(RenderTmuxConf(config.Default().WithDir(dir), stub)), 0o644); err != nil {
		t.Fatal(err)
	}
	sock := fmt.Sprintf("devhub-hooktest-%d", os.Getpid())
	tm := func(args ...string) (string, error) {
		out, err := exec.Command("tmux", append([]string{"-L", sock, "-f", "/dev/null"}, args...)...).CombinedOutput()
		return string(out), err
	}
	t.Cleanup(func() { _, _ = tm("kill-server") })
	if out, err := tm("new-session", "-d", "-s", "a", "-x", "80", "-y", "24"); err != nil {
		t.Fatalf("new-session: %v %s", err, out)
	}
	if out, err := tm("source-file", conf); err != nil {
		t.Fatalf("source-file: %v %s", err, out)
	}
	if out, err := tm("new-window", "-d", "-t", "a"); err != nil {
		t.Fatalf("new-window: %v %s", err, out)
	}
	if out, err := tm("select-window", "-t", "a:1"); err != nil {
		t.Fatalf("select-window: %v %s", err, out)
	}
	var got string
	for i := 0; i < 50; i++ {
		b, _ := os.ReadFile(argsFile)
		got = string(b)
		if got != "" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !strings.Contains(got, "argc=1 touch") {
		hooks, _ := tm("show-hooks", "-g", "after-select-window")
		t.Fatalf("hook should run stub with exactly 'touch', got %q\nhook: %s", got, hooks)
	}
}
