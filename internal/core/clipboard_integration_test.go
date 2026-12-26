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

func TestMouseDragEndCopiesWithoutLeavingCopyMode(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	dir := t.TempDir()
	clipFile := filepath.Join(dir, "clip.txt")
	stubDir := filepath.Join(dir, "bin")
	if err := os.MkdirAll(stubDir, 0o755); err != nil {
		t.Fatal(err)
	}
	stub := filepath.Join(stubDir, "pbcopy")
	script := fmt.Sprintf("#!/bin/sh\ncat > '%s'\n", clipFile)
	if err := os.WriteFile(stub, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", stubDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	conf := filepath.Join(dir, "tmux.conf")
	body := RenderTmuxConf(config.Default().WithDir(dir), filepath.Join(dir, "devhub"))
	if err := os.WriteFile(conf, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body, Quote(stub)) {
		t.Fatalf("conf should quote stub pbcopy %s:\n%s", stub, body)
	}

	token := "CLIPBOARD_TEST_TOKEN"
	sock := fmt.Sprintf("devhub-cliptest-%d", os.Getpid())
	tm := func(args ...string) (string, error) {
		out, err := exec.Command("tmux", append([]string{"-L", sock, "-f", "/dev/null"}, args...)...).CombinedOutput()
		return string(out), err
	}
	t.Cleanup(func() { _, _ = tm("kill-server") })
	if out, err := tm("new-session", "-d", "-s", "clip", "-x", "80", "-y", "24", "sh", "-c", "printf '"+token+"\\n'; sleep 60"); err != nil {
		t.Fatalf("new-session: %v %s", err, out)
	}
	if out, err := tm("source-file", conf); err != nil {
		t.Fatalf("source-file: %v %s", err, out)
	}

	var captured string
	for i := 0; i < 50; i++ {
		out, err := tm("capture-pane", "-p", "-t", "clip")
		if err == nil && strings.Contains(out, token) {
			captured = out
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if captured == "" {
		t.Fatal("pane never showed token")
	}

	if out, err := tm("copy-mode", "-t", "clip"); err != nil {
		t.Fatalf("copy-mode: %v %s", err, out)
	}
	if out, err := tm("send-keys", "-t", "clip", "-X", "history-top"); err != nil {
		t.Fatalf("history-top: %v %s", err, out)
	}
	if out, err := tm("send-keys", "-t", "clip", "-X", "select-line"); err != nil {
		t.Fatalf("select-line: %v %s", err, out)
	}

	bind, err := tm("list-keys", "-T", "copy-mode-vi", "MouseDragEnd1Pane")
	if err != nil {
		t.Fatalf("list-keys: %v %s", err, bind)
	}
	cmd := extractCopyPipeCommand(bind)
	if cmd == "" {
		t.Fatalf("could not parse copy-pipe from binding:\n%s", bind)
	}
	args := []string{"send-keys", "-t", "clip", "-X"}
	args = append(args, splitTmuxArgs(cmd)...)
	if out, err := tm(args...); err != nil {
		t.Fatalf("run binding %v: %v %s", args, err, out)
	}

	var got string
	for i := 0; i < 50; i++ {
		b, _ := os.ReadFile(clipFile)
		got = string(b)
		if strings.Contains(got, token) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !strings.Contains(got, token) {
		t.Fatalf("stub pbcopy should receive %q, got %q\nbinding: %s", token, got, bind)
	}

	mode, err := tm("display-message", "-p", "-t", "clip", "#{pane_in_mode}")
	if err != nil {
		t.Fatalf("pane_in_mode: %v %s", err, mode)
	}
	if strings.TrimSpace(mode) != "1" {
		t.Fatalf("should stay in copy-mode after copy-pipe-no-clear, pane_in_mode=%q", mode)
	}
}

func extractCopyPipeCommand(bind string) string {
	const marker = "send-keys -X "
	i := strings.Index(bind, marker)
	if i < 0 {
		return ""
	}
	return strings.TrimSpace(bind[i+len(marker):])
}

func splitTmuxArgs(s string) []string {
	var args []string
	var cur strings.Builder
	inQuote := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '\'' {
			inQuote = !inQuote
			continue
		}
		if c == ' ' && !inQuote {
			if cur.Len() > 0 {
				args = append(args, cur.String())
				cur.Reset()
			}
			continue
		}
		cur.WriteByte(c)
	}
	if cur.Len() > 0 {
		args = append(args, cur.String())
	}
	return args
}
