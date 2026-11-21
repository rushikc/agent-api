package hotkey

import (
	"os/exec"
	"strings"
)

func ParseCodesignVerbose(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	adhoc := strings.Contains(s, "Signature=adhoc") || strings.Contains(s, "flags=0x2(adhoc)")
	var authorities []string
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if name, ok := strings.CutPrefix(line, "Authority="); ok && name != "" {
			authorities = append(authorities, name)
		}
	}
	if len(authorities) == 0 {
		if adhoc || strings.Contains(s, "(adhoc)") {
			return "signature: ad-hoc (will re-prompt on rebuild)"
		}
		return "signature: unknown"
	}
	name := authorities[0]
	if strings.Contains(name, "devhub-dev") {
		return "signature: devhub-dev (stable)"
	}
	return "signature: " + name + " (stable)"
}

func FormatHelperSignature(path string) string {
	if path == "" {
		return "signature: unknown"
	}
	cmd := exec.Command("codesign", "-dv", "--verbose=2", path)
	out, _ := cmd.CombinedOutput()
	if len(out) == 0 {
		return "signature: unknown"
	}
	return ParseCodesignVerbose(string(out))
}
