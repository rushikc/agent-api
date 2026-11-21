package hotkey

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveTmuxLookPath(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "tmux")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	old := tmuxFallbacks
	tmuxFallbacks = nil
	t.Cleanup(func() { tmuxFallbacks = old })
	got, err := ResolveTmux()
	if err != nil {
		t.Fatal(err)
	}
	want, _ := filepath.Abs(fake)
	if got != want && got != fake {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestResolveTmuxMissing(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	old := tmuxFallbacks
	tmuxFallbacks = []string{filepath.Join(t.TempDir(), "no-tmux")}
	t.Cleanup(func() { tmuxFallbacks = old })
	if _, err := ResolveTmux(); err == nil {
		t.Fatal("expected error")
	}
}

func TestPlistXML(t *testing.T) {
	home := "/Users/test"
	xml := PlistXML("/Users/test/bin/devhub-hotkey", "/opt/homebrew/bin/tmux", "/Users/test/.devhub/logs/hotkey.log", LaunchdPATH(home))
	for _, want := range []string{
		"EnvironmentVariables",
		"DEVHUB_TMUX",
		"/opt/homebrew/bin/tmux",
		"PATH",
		"bin:/opt/homebrew/bin:/usr/local/bin",
		"<key>LANG</key><string>en_US.UTF-8</string>",
		"<key>LC_ALL</key><string>en_US.UTF-8</string>",
		LaunchdLabel,
		"/Users/test/bin/devhub-hotkey",
	} {
		if !strings.Contains(xml, want) {
			t.Errorf("missing %q in\n%s", want, xml)
		}
	}
}

func TestTrustLabel(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hotkey-state.json")
	if got := TrustLabel(path); got != "unknown (helper not running)" {
		t.Fatalf("missing file: %q", got)
	}
	if err := os.WriteFile(path, []byte(`{"pid":1,"trusted":true,"last_trigger":0}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := TrustLabel(path); got != "unknown (helper not running)" {
		t.Fatalf("stale pid: %q", got)
	}
}

func TestLaunchdPATH(t *testing.T) {
	got := LaunchdPATH("/Users/me")
	if !strings.HasPrefix(got, "/Users/me/bin:") {
		t.Fatal(got)
	}
	if !strings.Contains(got, "/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin") {
		t.Fatal(got)
	}
}
