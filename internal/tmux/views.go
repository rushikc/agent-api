package tmux

import (
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/rushikesh/devhub/internal/config"
)

func ClientKey(client string) string {
	client = strings.TrimSpace(client)
	if client == "" {
		return "local"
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
	link, err := os.Readlink("/dev/fd/0")
	if err != nil {
		return "/dev/tty"
	}
	link = strings.TrimSpace(link)
	if strings.HasPrefix(link, "/dev/tty") || strings.HasPrefix(link, "/dev/pts/") {
		return link
	}
	return "/dev/tty"
}
