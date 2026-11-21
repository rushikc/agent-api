package core

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/rushikesh/devhub/internal/config"
	"github.com/rushikesh/devhub/internal/tmux"
)

func TestApplyTmuxConfSourcesOnNewServer(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	sock := fmt.Sprintf("devhub-itest-%d", os.Getpid())
	t.Setenv("DEVHUB_TMUX_SOCKET", sock)
	t.Setenv("DEVHUB_DETACH", "1")
	kill := exec.Command("tmux", "-L", sock, "kill-server")
	_ = kill.Run()
	t.Cleanup(func() {
		_ = exec.Command("tmux", "-L", sock, "kill-server").Run()
	})

	dir := t.TempDir()
	cfg := config.Default().WithDir(dir)
	if err := os.MkdirAll(cfg.Dir(), 0o755); err != nil {
		t.Fatal(err)
	}
	cli := tmux.New()
	if cli.Socket != sock {
		t.Fatalf("socket %q want %q", cli.Socket, sock)
	}
	svc := &Service{Cfg: cfg, Tmux: cli}
	if err := svc.EnsureMain(); err != nil {
		t.Fatal(err)
	}

	prefix, err := cli.ShowOption("prefix")
	if err != nil {
		t.Fatal(err)
	}
	if prefix != config.DefaultPrefix {
		t.Fatalf("prefix %q want %s", prefix, config.DefaultPrefix)
	}
	keys, err := cli.ListKeys("prefix")
	if err != nil {
		t.Fatal(err)
	}
	if !prefixKeyBound(keys, "s") {
		t.Fatalf("prefix s not bound:\n%s", keys)
	}
	if !strings.Contains(keys, "display-popup") || !strings.Contains(keys, "picker") {
		t.Fatalf("prefix s should run devhub picker:\n%s", keys)
	}
	exe := svc.Executable()
	for _, name := range []string{"after-select-window", "client-session-changed"} {
		hooks, err := cli.ShowHooks(name)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(hooks, "touch") {
			t.Fatalf("%s missing touch:\n%s", name, hooks)
		}
		if exe != "" && !strings.Contains(hooks, exe) && !strings.Contains(hooks, "devhub") {
			t.Fatalf("%s missing exe:\n%s", name, hooks)
		}
		if strings.Contains(hooks, "#{") {
			t.Fatalf("%s still has #{:\n%s", name, hooks)
		}
	}
	if !strings.Contains(keys, "jump 1") {
		t.Fatalf("jump 1 missing:\n%s", keys)
	}
	for _, line := range strings.Split(keys, "\n") {
		if strings.Contains(line, "jump 1") && strings.Contains(line, "#{") {
			t.Fatalf("jump 1 still has #{: %s", line)
		}
	}
}

func TestMissingPrefixBindings(t *testing.T) {
	empty := MissingPrefixBindings("")
	if len(empty) == 0 {
		t.Fatal("expected missing keys on empty list-keys")
	}
	var b strings.Builder
	b.WriteString("bind-key    -T prefix       Space display-popup -E panel\n")
	for _, p := range PopupBindings() {
		fmt.Fprintf(&b, "bind-key    -T prefix       %s display-popup -E %s\n", p.Key, p.UI)
	}
	if miss := MissingPrefixBindings(b.String()); len(miss) != 0 {
		t.Fatalf("got missing %v", miss)
	}
}
