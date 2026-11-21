package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSanitizeClientName(t *testing.T) {
	if got := SanitizeClientName("/dev/ttys001"); got != "-dev-ttys001" {
		t.Fatalf("got %q", got)
	}
}

func TestPanelPIDWriteRemoveAndStale(t *testing.T) {
	dir := t.TempDir()
	path := PanelPIDPath(dir, "/dev/ttys001")
	want := filepath.Join(dir, "run", "panel--dev-ttys001.pid")
	if path != want {
		t.Fatalf("path %q want %q", path, want)
	}
	if err := WritePanelPID(path, os.Getpid()); err != nil {
		t.Fatal(err)
	}
	pid, ok := ReadPIDFile(path)
	if !ok || pid != os.Getpid() {
		t.Fatalf("read pid %d ok=%v", pid, ok)
	}
	if !ProcessAlive(pid) {
		t.Fatal("self pid should be alive")
	}
	if err := RemovePanelPID(path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("pid file still there: %v", err)
	}

	stale := 1 << 30
	if ProcessAlive(stale) {
		t.Skip("pid 1<<30 unexpectedly alive")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("1073741824\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := WritePanelPID(path, os.Getpid()); err != nil {
		t.Fatal(err)
	}
	pid, ok = ReadPIDFile(path)
	if !ok || pid != os.Getpid() {
		t.Fatalf("stale not replaced: %d %v", pid, ok)
	}
}
