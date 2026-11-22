package tmux

import (
	"os"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestFakeNewSessionRequiresDh(t *testing.T) {
	f := NewFake()
	if err := f.NewSession(SessionOpts{Name: "6", Cwd: "/tmp"}); err == nil {
		t.Fatal("expected refuse")
	}
}

func TestRequireDevhubSessionName(t *testing.T) {
	if err := RequireDevhubSessionName("dh-main"); err != nil {
		t.Fatal(err)
	}
	if err := RequireDevhubSessionName("6"); err == nil {
		t.Fatal("expected refuse")
	}
	if err := RequireDevhubSessionName(""); err == nil {
		t.Fatal("expected refuse empty")
	}
}

func TestSplitPipe2(t *testing.T) {
	a, b, ok := SplitPipe2("dh-main|@5\n")
	if !ok || a != "dh-main" || b != "@5" {
		t.Fatalf("%q %q %v", a, b, ok)
	}
	if _, _, ok := SplitPipe2("only"); ok {
		t.Fatal("expected fail")
	}
}

func TestParseVersion(t *testing.T) {
	cases := []struct {
		in          string
		maj, min    int
		ok          bool
		wantVersion bool
	}{
		{"tmux 3.3", 3, 3, true, true},
		{"tmux 3.3a", 3, 3, true, true},
		{"tmux 3.4", 3, 4, true, true},
		{"tmux 3.2a", 3, 2, true, false},
		{"tmux 2.9", 2, 9, true, false},
		{"tmux 4.0", 4, 0, true, true},
	}
	for _, tc := range cases {
		maj, min, err := ParseVersion(tc.in)
		if err != nil {
			t.Fatalf("%s: %v", tc.in, err)
		}
		if maj != tc.maj || min != tc.min {
			t.Errorf("%s: got %d.%d want %d.%d", tc.in, maj, min, tc.maj, tc.min)
		}
		if VersionOK(maj, min) != tc.wantVersion {
			t.Errorf("%s: VersionOK=%v want %v", tc.in, VersionOK(maj, min), tc.wantVersion)
		}
	}
}

func TestParsePaneIndexAndActivity(t *testing.T) {
	line := "dh-krayon\tv2\t@3\t%12\t4242\t0\t\t/tmp/k\tdh-krayon:v2\t2\t1700000000"
	p, err := parsePane(line)
	if err != nil {
		t.Fatal(err)
	}
	if p.Window != "v2" || p.WindowIndex != 2 || p.PID != 4242 {
		t.Fatalf("%+v", p)
	}
	if !p.Activity.Equal(time.Unix(1700000000, 0)) {
		t.Fatalf("activity %v", p.Activity)
	}
	old, err := parsePane("dh-krayon\tv1\t@1\t%1\t1\t0\t\t/tmp\tdh-krayon:v1")
	if err != nil {
		t.Fatal(err)
	}
	if old.WindowIndex != 0 || !old.Activity.IsZero() {
		t.Fatalf("legacy %+v", old)
	}
}

func TestProjectFromSession(t *testing.T) {
	p, ok := ProjectFromSession("dh-krayon")
	if !ok || p != "krayon" {
		t.Fatalf("got %q %v", p, ok)
	}
	if _, ok := ProjectFromSession("dh-main"); ok {
		t.Fatal("dh-main should not be a project")
	}
	if _, ok := ProjectFromSession("dh-shadow-krayon"); ok {
		t.Fatal("shadow session should not be a project")
	}
	p, ok = ProjectFromSession("dh-doc-mate~ttys008")
	if !ok || p != "doc-mate" {
		t.Fatalf("view project got %q %v", p, ok)
	}
	if _, ok := ProjectFromSession("dh-main~ttys008"); ok {
		t.Fatal("dh-main~ should not be a project")
	}
}

func TestTTYNameEmptyWithoutTTY(t *testing.T) {
	var st unix.Stat_t
	if err := unix.Fstat(int(os.Stdin.Fd()), &st); err == nil && st.Mode&unix.S_IFMT == unix.S_IFCHR {
		t.Skip("stdin is a tty")
	}
	if got := TTYName(); got != "" {
		t.Fatalf("TTYName %q want empty", got)
	}
}

func TestFakeDestroyUnattachedKillsUnattached(t *testing.T) {
	f := NewFake()
	if err := f.NewSession(SessionOpts{Name: "dh-main~tab", Cwd: "/tmp", DestroyUnattached: true}); err != nil {
		t.Fatal(err)
	}
	s := f.Sessions["dh-main~tab"]
	if s == nil {
		t.Fatal("ephemeral session should exist before attach")
	}
	if s.Options["destroy-unattached"] == "on" {
		t.Fatal("destroy-unattached must not be set at create")
	}
	if s.Options[EphemeralFlag] != "1" {
		t.Fatalf("want @dh_ephemeral=1 got %q", s.Options[EphemeralFlag])
	}
	if err := f.SetOption("dh-main~tab", "destroy-unattached", "on"); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.Sessions["dh-main~tab"]; ok {
		t.Fatal("destroy-unattached on unattached session should delete it")
	}
}

func TestFakeSwitchClientArmsDestroyUnattached(t *testing.T) {
	f := NewFake()
	if err := f.NewSession(SessionOpts{Name: "dh-main~tab", Cwd: "/tmp", DestroyUnattached: true}); err != nil {
		t.Fatal(err)
	}
	if err := f.SwitchClient("dh-main~tab", "/dev/ttys001"); err != nil {
		t.Fatal(err)
	}
	s := f.Sessions["dh-main~tab"]
	if s == nil {
		t.Fatal("session should survive attach")
	}
	if s.Options["destroy-unattached"] != "on" {
		t.Fatal("destroy-unattached should be armed after attach")
	}
}

func TestViewNaming(t *testing.T) {
	if ClientKey("/dev/ttys003") != "ttys003" {
		t.Fatalf("ClientKey %q", ClientKey("/dev/ttys003"))
	}
	if ClientKey("/dev/ttys008") != "ttys008" {
		t.Fatalf("ClientKey %q", ClientKey("/dev/ttys008"))
	}
	if got := ViewSession("dh-doc-mate", "/dev/ttys008"); got != "dh-doc-mate~ttys008" {
		t.Fatalf("ViewSession %q", got)
	}
	if !IsView("dh-doc-mate~ttys008") || IsView("dh-doc-mate") {
		t.Fatal("IsView")
	}
	if BaseOf("dh-doc-mate~ttys008") != "dh-doc-mate" || BaseOf("dh-doc-mate") != "dh-doc-mate" {
		t.Fatal("BaseOf")
	}
	if !IsMainTab("dh-main~ttys008") || !IsMainTab("dh-main") || IsMainTab("dh-doc-mate~A") {
		t.Fatal("IsMainTab")
	}
	got, ok := CanonicalTarget("dh-doc-mate~A:@2")
	if !ok || got != "dh-doc-mate:@2" {
		t.Fatalf("CanonicalTarget %q %v", got, ok)
	}
	if _, ok := CanonicalTarget("dh-main~A:@1"); ok {
		t.Fatal("main tab should be ignored")
	}
	if !IsNumericName("6") || IsNumericName("dh-6") || IsNumericName("notes") {
		t.Fatal("IsNumericName")
	}
}
