package janitor

import (
	"testing"
	"time"

	"github.com/rushikesh/devhub/internal/monitor"
	"github.com/rushikesh/devhub/internal/registry"
	"github.com/rushikesh/devhub/internal/tmux"
)

type treeSrc struct {
	ch map[int32][]int32
}

func (t treeSrc) Children(pid int32) ([]int32, error) { return t.ch[pid], nil }
func (t treeSrc) CPUTimes(pid int32) (float64, error) { return 0, nil }
func (t treeSrc) RSS(pid int32) (uint64, error)       { return 0, nil }
func (t treeSrc) StartTime(pid int32) (int64, error)  { return 0, nil }

func TestCanKillDenylist(t *testing.T) {
	if err := CanKill(1, "launchd", 0, 501); err == nil {
		t.Fatal("pid 1")
	}
	if err := CanKill(400, "node", 501, 501); err == nil {
		t.Fatal("pid < 500")
	}
	if err := CanKill(999, "WindowServer", 501, 501); err == nil {
		t.Fatal("WindowServer")
	}
	if err := CanKill(999, "node", 502, 501); err == nil {
		t.Fatal("other user")
	}
	if err := CanKill(999, "node", 501, 501); err != nil {
		t.Fatal(err)
	}
}

func TestParseListenAddr(t *testing.T) {
	cases := []struct {
		in   string
		host string
		port int
		ok   bool
	}{
		{"127.0.0.1:3000", "127.0.0.1", 3000, true},
		{"*:5000", "*", 5000, true},
		{"[::1]:5173", "::1", 5173, true},
		{"[fe80::1%lo0]:8080", "fe80::1%lo0", 8080, true},
		{"TCP [::1]:5173 (LISTEN)", "::1", 5173, true},
		{"::1", "", 0, false},
		{"no-colon", "", 0, false},
		{"127.0.0.1:abc", "", 0, false},
		{"", "", 0, false},
		{":0", "", 0, false},
		{"127.0.0.1:65536", "", 0, false},
	}
	for _, c := range cases {
		host, port, ok := parseListenAddr(c.in)
		if host != c.host || port != c.port || ok != c.ok {
			t.Fatalf("%q: got host=%q port=%d ok=%v want host=%q port=%d ok=%v",
				c.in, host, port, ok, c.host, c.port, c.ok)
		}
	}
}

func TestMergeListenPortsDedupeIPv4IPv6(t *testing.T) {
	rows := []listenRow{
		{PID: 10, Cmd: "node", Host: "127.0.0.1", Port: 5173},
		{PID: 10, Cmd: "node", Host: "::1", Port: 5173},
		{PID: 11, Cmd: "python", Host: "*", Port: 5173},
	}
	out := mergeListenPorts(rows, nil, treeSrc{}, nil, []monitor.Proc{
		{PID: 10, PPID: 50, Name: "node", Cwd: "/tmp"},
		{PID: 11, PPID: 50, Name: "python", Cwd: "/tmp"},
	})
	if len(out) != 2 {
		t.Fatalf("rows %d want 2: %+v", len(out), out)
	}
	if out[0].Port != 5173 || out[0].PID != 10 {
		t.Fatalf("first %+v", out[0])
	}
	if len(out[0].Hosts) != 2 || out[0].Hosts[0] != "127.0.0.1" || out[0].Hosts[1] != "::1" {
		t.Fatalf("hosts %v", out[0].Hosts)
	}
	if out[1].PID != 11 || len(out[1].Hosts) != 1 || out[1].Hosts[0] != "*" {
		t.Fatalf("second %+v", out[1])
	}
}

func TestParseLsofPCN(t *testing.T) {
	raw := "p10\ncvite\nn127.0.0.1:5173\nn[::1]:5173\np11\ncpython\nn*:5173\n"
	rows := parseLsofPCN(raw)
	if len(rows) != 3 {
		t.Fatalf("got %d %+v", len(rows), rows)
	}
	if rows[0].PID != 10 || rows[0].Host != "127.0.0.1" || rows[0].Port != 5173 {
		t.Fatalf("row0 %+v", rows[0])
	}
	if rows[1].Host != "::1" {
		t.Fatalf("row1 %+v", rows[1])
	}
	if rows[2].PID != 11 || rows[2].Cmd != "python" {
		t.Fatalf("row2 %+v", rows[2])
	}
}

func TestMatchSessionWalksTree(t *testing.T) {
	src := treeSrc{ch: map[int32][]int32{100: {101, 102}, 101: {103}}}
	sessions := []registry.Session{{ID: 1, Project: "krayon", Name: "web", PanePID: 100}}
	owner, proj, name, id := matchSession(103, sessions, src)
	if owner != "krayon/web" || proj != "krayon" || name != "web" || id != 1 {
		t.Fatalf("%s %s %s %d", owner, proj, name, id)
	}
	owner, _, _, _ = matchSession(999, sessions, src)
	if owner != "external" {
		t.Fatal(owner)
	}
	_ = monitor.WalkTree
}

func TestListIdleActiveNoChildStaleActivity(t *testing.T) {
	now := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	sessions := []registry.Session{
		{Project: "doc-mate", Name: "v1", Kind: registry.KindActive, Status: registry.StatusRunning, PanePID: 100, TmuxTarget: "dh-doc-mate:@0"},
		{Project: "doc-mate", Name: "v2", Kind: registry.KindActive, Status: registry.StatusRunning, PanePID: 200, TmuxTarget: "dh-doc-mate:@1"},
		{Project: "doc-mate", Name: "v3", Kind: registry.KindActive, Status: registry.StatusRunning, PanePID: 300, TmuxTarget: "dh-doc-mate:@2"},
		{Project: "doc-mate", Name: "web", Kind: registry.KindShadow, Status: registry.StatusRunning, PanePID: 400, TmuxTarget: "dh-shadow-doc-mate:@0"},
	}
	panes := []tmux.Pane{
		{Session: "dh-doc-mate", Window: "v1", Target: "dh-doc-mate:@0", Activity: now.Add(-3 * time.Hour)},
		{Session: "dh-doc-mate", Window: "v2", Target: "dh-doc-mate:@1", Activity: now.Add(-3 * time.Hour)},
		{Session: "dh-doc-mate", Window: "v3", Target: "dh-doc-mate:@2", Activity: now.Add(-30 * time.Minute)},
		{Session: "dh-shadow-doc-mate", Window: "web", Target: "dh-shadow-doc-mate:@0", Activity: now.Add(-5 * time.Hour)},
	}
	src := treeSrc{ch: map[int32][]int32{100: nil, 200: {201}, 300: nil, 400: nil}}
	got := ListIdle(sessions, panes, src, now)
	if len(got) != 1 || got[0].Ref != "doc-mate/v1" {
		t.Fatalf("%+v", got)
	}
}

func TestListStraySessions(t *testing.T) {
	got := ListStraySessions([]tmux.Session{
		{Name: "dh-main"},
		{Name: "6"},
		{Name: "dh-doc-mate"},
		{Name: "7"},
	})
	if len(got) != 2 || got[0].Session != "6" || got[1].Session != "7" {
		t.Fatalf("%+v", got)
	}
}
