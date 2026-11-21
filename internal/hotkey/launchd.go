package hotkey

import (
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

func Install(helper, logPath string) (string, error) {
	if helper == "" {
		var err error
		helper, err = FindHelper()
		if err != nil {
			return "", err
		}
	}
	tmuxPath, err := ResolveTmux()
	if err != nil {
		return "", err
	}
	plist, err := PlistPath()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(plist), 0o755); err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		return "", err
	}
	home, _ := os.UserHomeDir()
	body := PlistXML(helper, tmuxPath, logPath, LaunchdPATH(home))
	if err := os.WriteFile(plist, []byte(body), 0o644); err != nil {
		return "", err
	}
	uid := os.Getuid()
	domain := "gui/" + strconv.Itoa(uid)
	_ = exec.Command("launchctl", "bootout", domain+"/"+LaunchdLabel).Run()
	if out, err := exec.Command("launchctl", "bootstrap", domain, plist).CombinedOutput(); err != nil {
		if !strings.Contains(string(out), "Already loaded") && !strings.Contains(string(out), "service already loaded") {
			return "", fmt.Errorf("launchctl bootstrap: %w\n%s", err, out)
		}
	}
	_ = exec.Command("launchctl", "enable", domain+"/"+LaunchdLabel).Run()
	if out, err := exec.Command("launchctl", "kickstart", "-k", domain+"/"+LaunchdLabel).CombinedOutput(); err != nil {
		if !strings.Contains(string(out), "Could not find service") {
			return "", fmt.Errorf("launchctl kickstart: %w\n%s", err, out)
		}
	}
	return plist, nil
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
	return nil
}

func Running() bool {
	uid := os.Getuid()
	out, err := exec.Command("launchctl", "print", fmt.Sprintf("gui/%d/%s", uid, LaunchdLabel)).CombinedOutput()
	if err != nil {
		return false
	}
	s := string(out)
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
