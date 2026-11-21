package hotkey

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func TestSwiftTapDetector(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("swift helper is macOS-only")
	}
	if _, err := exec.LookPath("swiftc"); err != nil {
		t.Skip("swiftc not installed")
	}
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("caller")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "../.."))
	out := filepath.Join(t.TempDir(), "tapdetect-test")
	cmd := exec.Command("swiftc", "-o", out,
		filepath.Join(root, "hotkey", "TapDetector.swift"),
		filepath.Join(root, "hotkey", "PanelPid.swift"),
		filepath.Join(root, "hotkey", "ClientLookup.swift"),
		filepath.Join(root, "hotkey", "TapDetectorTests.swift"),
	)
	cmd.Dir = root
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("swiftc: %v\n%s", err, b)
	}
	run := exec.Command(out)
	run.Env = os.Environ()
	if b, err := run.CombinedOutput(); err != nil {
		t.Fatalf("swift tests: %v\n%s", err, b)
	}
}
