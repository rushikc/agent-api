package hotkey

import (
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

func Install(helper, logPath string) (string, error) {
	if helper == "" {
		var err error
		helper, err = FindHelper()
		if err != nil {
			return "", err
		}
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
	body := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>%s</string>
  <key>ProgramArguments</key>
  <array><string>%s</string></array>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>StandardOutPath</key><string>%s</string>
  <key>StandardErrorPath</key><string>%s</string>
</dict>
</plist>
`, LaunchdLabel, helper, logPath, logPath)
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
	_ = exec.Command("launchctl", "kickstart", "-k", domain+"/"+LaunchdLabel).Run()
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

func Trusted(helper string) bool {
	if helper == "" {
		var err error
		helper, err = FindHelper()
		if err != nil {
			return false
		}
	}
	cmd := exec.Command(helper, "--check-trust")
	return cmd.Run() == nil
}
