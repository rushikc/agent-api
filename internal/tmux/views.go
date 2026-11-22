package tmux

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"github.com/rushikesh/devhub/internal/config"
	"golang.org/x/sys/unix"
)

func ClientKey(client string) string {
	client = strings.TrimSpace(client)
	if client == "" {
		return "local-" + strconv.Itoa(os.Getpid())
	}
	return config.SanitizeClientName(filepath.Base(client))
}

func ViewSession(base, client string) string {
	base = BaseOf(strings.TrimSpace(base))
	if base == "" {
		base = MainSession
	}
	return base + ViewSep + ClientKey(client)
}

func IsView(name string) bool {
	return IsDevhubSession(name) && strings.Contains(name, ViewSep)
}

func BaseOf(name string) string {
	if i := strings.Index(name, ViewSep); i >= 0 {
		return name[:i]
	}
	return name
}

func IsMainTab(name string) bool {
	return BaseOf(name) == MainSession
}

func IsNumericName(name string) bool {
	if name == "" {
		return false
	}
	for _, r := range name {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

func CanonicalTarget(target string) (string, bool) {
	target = strings.TrimSpace(target)
	if target == "" {
		return "", false
	}
	sess, win, ok := strings.Cut(target, ":")
	if !ok {
		sess = target
		win = ""
	}
	if IsMainTab(sess) {
		return "", false
	}
	base := BaseOf(sess)
	if win == "" {
		return base, true
	}
	return base + ":" + win, true
}

func NormalizeTarget(target string) string {
	target = strings.TrimSpace(target)
	if target == "" {
		return ""
	}
	sess, win, ok := strings.Cut(target, ":")
	if !ok {
		return BaseOf(target)
	}
	return BaseOf(sess) + ":" + win
}

func TTYName() string {
	var st unix.Stat_t
	if err := unix.Fstat(int(os.Stdin.Fd()), &st); err == nil && st.Mode&unix.S_IFMT == unix.S_IFCHR {
		if p := ttyByRdev(uint64(st.Rdev)); p != "" {
			return p
		}
	}
	cmd := exec.Command("/usr/bin/tty")
	cmd.Stdin = os.Stdin
	out, err := cmd.Output()
	path := strings.TrimSpace(string(out))
	if err == nil && strings.HasPrefix(path, "/dev/") {
		return path
	}
	return ""
}

func ttyByRdev(rdev uint64) string {
	for _, g := range []string{"/dev/ttys*", "/dev/pts/*"} {
		matches, _ := filepath.Glob(g)
		for _, p := range matches {
			var st unix.Stat_t
			if unix.Stat(p, &st) != nil {
				continue
			}
			if st.Mode&unix.S_IFMT != unix.S_IFCHR {
				continue
			}
			if uint64(st.Rdev) == rdev {
				return p
			}
		}
	}
	return ""
}
