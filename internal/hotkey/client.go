package hotkey

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/rushikesh/devhub/internal/tmux"
)

const listClientsFormat = "#{client_activity}|#{client_name}"

// ParseMostRecentClient matches hotkey/main.swift parseMostRecentClient.
func ParseMostRecentClient(out string) (string, bool) {
	bestName := ""
	bestAct := int64(-1)
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		actStr, name, ok := strings.Cut(line, "|")
		if !ok || name == "" {
			continue
		}
		act, err := strconv.ParseInt(actStr, 10, 64)
		if err != nil {
			continue
		}
		if act >= bestAct {
			bestAct = act
			bestName = name
		}
	}
	return bestName, bestName != ""
}

func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return s[:n]
}

func tmuxSocket() string {
	if v := os.Getenv("DEVHUB_TMUX_SOCKET"); v != "" {
		return v
	}
	return tmux.SocketName
}

func lookupEnv() []string {
	home, _ := os.UserHomeDir()
	env := append([]string{}, os.Environ()...)
	env = append(env,
		"LANG=en_US.UTF-8",
		"LC_ALL=en_US.UTF-8",
		"PATH="+LaunchdPATH(home),
	)
	return env
}

// LookupMostRecentClient runs the same list-clients query as the Swift helper.
func LookupMostRecentClient() (string, error) {
	bin, err := ResolveTmux()
	if err != nil {
		return "", err
	}
	if v := os.Getenv("DEVHUB_TMUX"); v != "" {
		if st, err := os.Stat(v); err == nil && !st.IsDir() {
			bin = v
		}
	}
	cmd := exec.Command(bin, "-L", tmuxSocket(), "list-clients", "-F", listClientsFormat)
	cmd.Env = lookupEnv()
	if v := os.Getenv("DEVHUB_TMUX"); v == "" {
		cmd.Env = append(cmd.Env, "DEVHUB_TMUX="+bin)
	}
	out, err := cmd.CombinedOutput()
	s := string(out)
	if err != nil {
		if name, ok := ParseMostRecentClient(s); ok {
			return name, nil
		}
		msg := strings.TrimSpace(s)
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("failed: %s", clip(msg, 200))
	}
	if name, ok := ParseMostRecentClient(s); ok {
		return name, nil
	}
	if strings.TrimSpace(s) == "" {
		return "", fmt.Errorf("no attached client on -L %s", tmuxSocket())
	}
	return "", fmt.Errorf("unparsed: %s", clip(s, 200))
}

func FormatClientLookup() string {
	name, err := LookupMostRecentClient()
	if err != nil {
		return "client lookup: " + err.Error()
	}
	return "client lookup: ok (" + name + ")"
}

func HelperCheckTrust(helper string) (bool, error) {
	if helper == "" {
		return false, fmt.Errorf("no helper")
	}
	cmd := exec.Command(helper, "--check-trust")
	err := cmd.Run()
	if err == nil {
		return true, nil
	}
	if _, ok := err.(*exec.ExitError); ok {
		return false, nil
	}
	return false, err
}

func TrustHint(running bool, stateLabel string, checkTrust bool, checkErr error) string {
	if !running {
		return ""
	}
	trusted := stateLabel == "true"
	if checkErr == nil && checkTrust {
		trusted = true
	}
	if checkErr == nil && !checkTrust {
		trusted = false
	}
	if trusted {
		return ""
	}
	return "hotkey accessibility: false after rebuild; re-enable " + LaunchdLabel + " in System Settings → Privacy & Security → Accessibility"
}
