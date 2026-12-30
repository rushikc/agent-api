package monitor

import (
	"path/filepath"
	"regexp"
	"strings"
)

var versionName = regexp.MustCompile(`^\d+\.\d+\.\d+`)

// IsClaudeProc reports whether p is a Claude Code CLI process. `comm` on macOS
// is the executable path, which is `.../claude`, `.../claude/versions/2.1.x`,
// or a bare version string, depending on how it was installed.
func IsClaudeProc(p Proc) bool {
	name := strings.TrimSpace(p.Name)
	if name == "" {
		return false
	}
	base := filepath.Base(name)
	lower := strings.ToLower(base)
	if strings.Contains(lower, "helper") || lower == "disclaimer" {
		return false
	}
	if lower == "claude" {
		return true
	}
	if versionName.MatchString(base) && strings.Contains(strings.ToLower(name), "claude") {
		return true
	}
	return false
}

// ClaudeCounts returns, for each root PID, how many Claude Code processes live
// in its process tree (root included).
func ClaudeCounts(procs []Proc, roots []int32) map[int32]int {
	kids := map[int32][]int32{}
	claude := map[int32]bool{}
	for _, p := range procs {
		kids[p.PPID] = append(kids[p.PPID], p.PID)
		if IsClaudeProc(p) {
			claude[p.PID] = true
		}
	}
	out := make(map[int32]int, len(roots))
	for _, root := range roots {
		if root <= 0 {
			continue
		}
		seen := map[int32]bool{}
		stack := []int32{root}
		n := 0
		for len(stack) > 0 {
			pid := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if seen[pid] {
				continue
			}
			seen[pid] = true
			if claude[pid] {
				n++
			}
			stack = append(stack, kids[pid]...)
		}
		out[root] = n
	}
	return out
}

// FormatSessionBadge renders the ports cell: a `claude` badge (with ×N when
// several run) followed by any listening ports.
func FormatSessionBadge(claude int, ports []int) string {
	p := FormatListenPorts(ports)
	if claude <= 0 {
		return p
	}
	b := "claude"
	if claude > 1 {
		b = "claude×" + itoa(claude)
	}
	if p == "" {
		return b
	}
	return b + " " + p
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var d []byte
	for n > 0 {
		d = append([]byte{byte('0' + n%10)}, d...)
		n /= 10
	}
	return string(d)
}
