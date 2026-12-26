package core

import (
	"strings"
	"testing"

	"github.com/rushikesh/devhub/internal/config"
)

func TestSanitizeName(t *testing.T) {
	got := sanitizeName([]string{"npm", "run", "dev"})
	if got != "npm-run-dev" {
		t.Fatal(got)
	}
	if sanitizeName(nil) != "shadow" {
		t.Fatal("empty")
	}
}

func TestRenderTmuxConf(t *testing.T) {
	cfg := config.Default()
	s := RenderTmuxConf(cfg, "/usr/local/bin/devhub")
	for _, want := range []string{
		"set-option -g prefix C-Space",
		"bind-key Space display-popup",
		"devhub panel",
		"set-hook -gu client-session-changed",
		"set-hook -gu after-select-window",
		"set-hook -g client-session-changed",
		"set-hook -g after-select-window",
		"run-shell -b",
		"' touch'",
		"bind-key s display-popup",
		"bind-key p display-popup",
		"bind-key P display-popup",
		"devhub scan-ui",
		"bind-key 1 run-shell",
		"devhub picker",
		"devhub shadows",
		"devhub top",
		"devhub projects",
		"devhub skills-ui",
		"devhub janitor",
		"devhub updown",
		"devhub gcp-ui",
		"devhub e2e-ui",
		"devhub alerts-ui",
		"/usr/local/bin/devhub",
		"jump 1",
		"set-option -g status off",
		"set-clipboard on",
		"set-option -g mouse on",
		"assume-paste-time 100",
	} {
		if !contains(s, want) {
			t.Errorf("missing %q in conf:\n%s", want, s)
		}
	}
	if contains(s, "bind-key -n M-") {
		t.Fatal("must not emit Option/Meta root bindings")
	}
	pipe := Quote(PbcopyPath())
	for _, table := range []string{"copy-mode", "copy-mode-vi"} {
		want := "bind-key -T " + table + " MouseDragEnd1Pane send-keys -X copy-pipe-no-clear " + pipe
		if !contains(s, want) {
			t.Errorf("missing %q in conf:\n%s", want, s)
		}
		down := "bind-key -T " + table + " MouseDown1Pane select-pane \\; send-keys -X cancel"
		if !contains(s, down) {
			t.Errorf("missing %q in conf:\n%s", down, s)
		}
		enter := "bind-key -T " + table + " Enter send-keys -X cancel \\; send-keys Enter"
		if !contains(s, enter) {
			t.Errorf("missing %q in conf:\n%s", enter, s)
		}
	}
	if contains(s, "clear-selection") {
		t.Error("MouseDown1Pane must cancel copy-mode, not only clear-selection")
	}
	if contains(s, `'dev `) || contains(s, `"dev `) {
		t.Fatal("tmux.conf must call devhub, not the dev symlink")
	}
	spaceLine := ""
	for _, line := range strings.Split(s, "\n") {
		if contains(line, "bind-key Space ") {
			spaceLine = line
			break
		}
	}
	if spaceLine == "" {
		t.Fatal("missing bind-key Space")
	}
	if !contains(spaceLine, "panel") {
		t.Fatalf("space binding missing panel: %s", spaceLine)
	}
	if contains(spaceLine, "#{") {
		t.Fatalf("space binding must not contain #{: %s", spaceLine)
	}
	for _, line := range strings.Split(s, "\n") {
		if !contains(line, "run-shell") && !contains(line, "display-popup") {
			continue
		}
		if contains(line, "#{") {
			t.Fatalf("run-shell/display-popup must not contain #{: %s", line)
		}
	}
	if contains(s, "status --short") {
		t.Fatal("status bar must not call status --short")
	}
	if contains(s, "status-left") || contains(s, "window-status-format") {
		t.Fatal("status bar must not set left text or window titles")
	}
	if contains(s, "set-option -g status 2") || contains(s, "status-format") {
		t.Fatal("status bar must be off, not multi-row")
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(sub) == 0 ||
		(func() bool {
			for i := 0; i+len(sub) <= len(s); i++ {
				if s[i:i+len(sub)] == sub {
					return true
				}
			}
			return false
		})())
}
