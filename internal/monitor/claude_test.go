package monitor

import "testing"

func TestClaudeCounts(t *testing.T) {
	procs := []Proc{
		{PID: 10, PPID: 1, Name: "/bin/zsh"},
		{PID: 11, PPID: 10, Name: "/Users/x/.local/share/claude/versions/2.1.5"},
		{PID: 12, PPID: 11, Name: "/usr/bin/node"},
		{PID: 20, PPID: 1, Name: "/bin/zsh"},
		{PID: 21, PPID: 20, Name: "/opt/homebrew/bin/node"},
		{PID: 30, PPID: 1, Name: "/Applications/Claude.app/Contents/Frameworks/Claude Helper.app/Contents/MacOS/Claude Helper"},
		{PID: 40, PPID: 1, Name: "/bin/zsh"},
		{PID: 41, PPID: 40, Name: "/Users/x/Library/Application Support/Claude/claude-code/claude"},
	}
	got := ClaudeCounts(procs, []int32{10, 20, 30, 40})
	if got[10] != 1 || got[20] != 0 || got[30] != 0 || got[40] != 1 {
		t.Fatalf("got %v", got)
	}
}

func TestFormatSessionBadge(t *testing.T) {
	cases := []struct {
		n     int
		ports []int
		want  string
	}{
		{0, nil, ""},
		{0, []int{3000}, ":3000"},
		{1, nil, "claude"},
		{1, []int{3000, 4000}, "claude :3000 :4000"},
		{2, nil, "claude×2"},
	}
	for _, c := range cases {
		if g := FormatSessionBadge(c.n, c.ports); g != c.want {
			t.Errorf("%d %v: got %q want %q", c.n, c.ports, g, c.want)
		}
	}
}
