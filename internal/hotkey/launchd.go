package hotkey

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	LaunchdLabel = "com.rushikesh.devhub.hotkey"
	PlistName    = "com.rushikesh.devhub.hotkey.plist"
)

var tmuxFallbacks = []string{"/opt/homebrew/bin/tmux", "/usr/local/bin/tmux"}

func PlistPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Library", "LaunchAgents", PlistName), nil
}

func FindHelper() (string, error) {
	exe, err := os.Executable()
	if err == nil {
		if r, err2 := filepath.EvalSymlinks(exe); err2 == nil {
			exe = r
		}
		sibling := filepath.Join(filepath.Dir(exe), "devhub-hotkey")
		if st, err := os.Stat(sibling); err == nil && !st.IsDir() {
			return sibling, nil
		}
	}
	if p, err := exec.LookPath("devhub-hotkey"); err == nil {
		return p, nil
	}
	home, _ := os.UserHomeDir()
	for _, dir := range []string{filepath.Join(home, "bin"), filepath.Join(home, ".local", "bin")} {
		p := filepath.Join(dir, "devhub-hotkey")
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, nil
		}
	}
	return "", fmt.Errorf("devhub-hotkey not found; run make hotkey && make install")
}

func ResolveTmux() (string, error) {
	if p, err := exec.LookPath("tmux"); err == nil {
		if abs, err := filepath.Abs(p); err == nil {
			return abs, nil
		}
		return p, nil
	}
	for _, p := range tmuxFallbacks {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, nil
		}
	}
	return "", fmt.Errorf("tmux not found (LookPath, /opt/homebrew/bin/tmux, /usr/local/bin/tmux)")
}

func LaunchdPATH(home string) string {
	return filepath.Join(home, "bin") + ":/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"
}

func PlistXML(helper, tmuxPath, logPath, pathEnv string) string {
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>%s</string>
  <key>ProgramArguments</key>
  <array><string>%s</string></array>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>EnvironmentVariables</key>
  <dict>
    <key>PATH</key><string>%s</string>
    <key>DEVHUB_TMUX</key><string>%s</string>
    <key>LANG</key><string>en_US.UTF-8</string>
    <key>LC_ALL</key><string>en_US.UTF-8</string>
  </dict>
  <key>StandardOutPath</key><string>%s</string>
  <key>StandardErrorPath</key><string>%s</string>
</dict>
</plist>
`, LaunchdLabel, helper, pathEnv, tmuxPath, logPath, logPath)
}

type InstallResult struct {
	Plist     string
	Restarted bool
}

func plistJSON(path string) (string, error) {
	out, err := exec.Command("plutil", "-convert", "json", "-o", "-", path).Output()
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func plistEquivalent(path, body string) bool {
	if _, err := os.Stat(path); err != nil {
		return false
	}
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "devhub-plist-*.xml")
	if err != nil {
		return false
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.WriteString(body); err != nil {
		tmp.Close()
		return false
	}
	if err := tmp.Close(); err != nil {
		return false
	}
	a, err1 := plistJSON(path)
	b, err2 := plistJSON(tmpName)
	if err1 != nil || err2 != nil {
		return false
	}
	return a == b
}

func fileSHA256(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

func helperChanged(helper, stamp string) bool {
	sum, err := fileSHA256(helper)
	if err != nil {
		return true
	}
	old, err := os.ReadFile(stamp)
	if err != nil {
		return true
	}
	return strings.TrimSpace(string(old)) != sum
}

func Install(helper, logPath string) (InstallResult, error) {
	var out InstallResult
	if helper == "" {
		var err error
		helper, err = FindHelper()
		if err != nil {
			return out, err
		}
	}
	tmuxPath, err := ResolveTmux()
	if err != nil {
		return out, err
	}
	plist, err := PlistPath()
	if err != nil {
		return out, err
	}
	out.Plist = plist
	if err := os.MkdirAll(filepath.Dir(plist), 0o755); err != nil {
		return out, err
	}
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		return out, err
	}
	home, _ := os.UserHomeDir()
	body := PlistXML(helper, tmuxPath, logPath, LaunchdPATH(home))
	plistChanged := !plistEquivalent(plist, body)
	if plistChanged {
		if err := os.WriteFile(plist, []byte(body), 0o644); err != nil {
			return out, err
		}
	}
	stamp := plist + ".sha256"
	if !plistChanged && !helperChanged(helper, stamp) && Loaded() {
		return out, nil
	}
	uid := os.Getuid()
	domain := "gui/" + strconv.Itoa(uid)
	_ = exec.Command("launchctl", "bootout", domain+"/"+LaunchdLabel).Run()
	if b, err := exec.Command("launchctl", "bootstrap", domain, plist).CombinedOutput(); err != nil {
		if !strings.Contains(string(b), "Already loaded") && !strings.Contains(string(b), "service already loaded") {
			return out, fmt.Errorf("launchctl bootstrap: %w\n%s", err, b)
		}
	}
	_ = exec.Command("launchctl", "enable", domain+"/"+LaunchdLabel).Run()
	if b, err := exec.Command("launchctl", "kickstart", "-k", domain+"/"+LaunchdLabel).CombinedOutput(); err != nil {
		if !strings.Contains(string(b), "Could not find service") {
			return out, fmt.Errorf("launchctl kickstart: %w\n%s", err, b)
		}
	}
	if sum, err := fileSHA256(helper); err == nil {
		_ = os.WriteFile(stamp, []byte(sum+"\n"), 0o644)
	}
	out.Restarted = true
	return out, nil
}

func Uninstall() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	plist := filepath.Join(home, "Library", "LaunchAgents", PlistName)
	uid := os.Getuid()
	domain := "gui/" + strconv.Itoa(uid)
	_ = exec.Command("launchctl", "bootout", domain+"/"+LaunchdLabel).Run()
	_ = os.Remove(plist)
	_ = os.Remove(plist + ".sha256")
	return nil
}

func launchctlPrint() (string, error) {
	uid := os.Getuid()
	out, err := exec.Command("launchctl", "print", fmt.Sprintf("gui/%d/%s", uid, LaunchdLabel)).CombinedOutput()
	return string(out), err
}

func Loaded() bool {
	s, err := launchctlPrint()
	if err != nil {
		return false
	}
	return !strings.Contains(s, "Could not find service")
}

func Running() bool {
	s, err := launchctlPrint()
	if err != nil {
		return false
	}
	return strings.Contains(s, "state = running") || strings.Contains(s, "pid = ")
}

type State struct {
	PID         int   `json:"pid"`
	Trusted     bool  `json:"trusted"`
	LastTrigger int64 `json:"last_trigger"`
	UpdatedAt   int64 `json:"updated_at"`
}

func ReadState(path string) (State, error) {
	var st State
	b, err := os.ReadFile(path)
	if err != nil {
		return st, err
	}
	if err := json.Unmarshal(b, &st); err != nil {
		return st, err
	}
	return st, nil
}

func helperPIDLive(pid int) bool {
	if pid <= 0 {
		return false
	}
	out, err := exec.Command("ps", "-p", strconv.Itoa(pid), "-o", "comm=").Output()
	if err != nil {
		return false
	}
	return strings.Contains(string(out), "devhub-hotkey")
}

// TrustLabel reads helper-written state. Missing or stale pid => unknown.
func TrustLabel(statePath string) string {
	st, err := ReadState(statePath)
	if err != nil || !helperPIDLive(st.PID) {
		return "unknown (helper not running)"
	}
	if st.Trusted {
		return "true"
	}
	return "false"
}
