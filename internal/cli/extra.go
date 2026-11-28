package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"syscall"

	"github.com/rushikesh/devhub/internal/client"
	"github.com/rushikesh/devhub/internal/config"
	"github.com/rushikesh/devhub/internal/core"
	"github.com/rushikesh/devhub/internal/daemon"
	"github.com/rushikesh/devhub/internal/e2e"
	"github.com/rushikesh/devhub/internal/hotkey"
	"github.com/rushikesh/devhub/internal/monitor"
	"github.com/rushikesh/devhub/internal/registry"
	"github.com/rushikesh/devhub/internal/shell"
	"github.com/rushikesh/devhub/internal/tmux"
	"github.com/spf13/cobra"
)

func binName() string {
	return filepath.Base(os.Args[0])
}

func newShellCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "shell",
		Short: "Install the project prompt badge",
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "install",
		Short: "Install ~/.devhub/shell/devhub.zsh and source it from ~/.zshrc",
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, err := config.Dir()
			if err != nil {
				return err
			}
			return runShellInstall(dir)
		},
	})
	return cmd
}

func runShellInstall(devhubDir string) error {
	zshrc, wrote, starship, err := shell.Install(devhubDir, "")
	if err != nil {
		return err
	}
	fmt.Println("wrote", filepath.Join(devhubDir, "shell", "devhub.zsh"))
	if wrote {
		fmt.Println("updated", zshrc, "(backup created)")
	} else {
		fmt.Println(zshrc, "already sources the hook")
	}
	if starship {
		fmt.Println()
		fmt.Println("Starship detected. Do not edit PROMPT; add this to ~/.config/starship.toml:")
		fmt.Println()
		fmt.Print(shell.StarshipSnippet())
	}
	return nil
}

func newDoctorCmd() *cobra.Command {
	var fix bool
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Check tmux bindings, daemon, and PATH",
		RunE: func(cmd *cobra.Command, args []string) error {
			term := os.Getenv("TERM_PROGRAM")
			fmt.Printf("TERM_PROGRAM=%s\n", term)
			if cfg, err := config.Load(); err == nil {
				fmt.Println("daemon:", daemon.Status(cfg))
				printDoctorChecks(cfg)
				if fix {
					if err := doctorFixProjects(cfg); err != nil {
						return err
					}
				}
			}
			printV3Doctor()
			return nil
		},
	}
	cmd.Flags().BoolVar(&fix, "fix", false, "offer to fix missing project paths")
	return cmd
}

func doctorFixProjects(cfg *config.Config) error {
	changed := false
	for name, p := range cfg.Projects {
		if _, err := os.Stat(p); err == nil {
			continue
		}
		hints := config.SuggestNearby(p)
		fmt.Printf("project %s: MISSING %s\n", name, p)
		if len(hints) > 0 {
			fmt.Printf("  suggestions: %s\n", strings.Join(hints, ", "))
			if confirmYes(fmt.Sprintf("  use %s?", hints[0]), false) {
				cfg.Projects[name] = hints[0]
				changed = true
				fmt.Println("  updated", name, "->", hints[0])
				continue
			}
		}
		if confirmYes("  remove this project from config?", false) {
			delete(cfg.Projects, name)
			changed = true
			fmt.Println("  removed", name)
		}
	}
	if !changed {
		return nil
	}
	if err := cfg.Save(); err != nil {
		return err
	}
	if c := tryDaemon(cfg); c != nil {
		_ = c.Reload()
	}
	return nil
}

func printDoctorChecks(cfg *config.Config) {
	cli := tmuxCLI()
	if v, err := cli.Version(); err != nil {
		fmt.Println("tmux:", err)
	} else {
		maj, min, perr := tmuxparse(v)
		ok := perr == nil && tmux.VersionOK(maj, min)
		fmt.Printf("tmux: %s (need >= 3.3) ok=%v\n", v, ok)
	}
	printViewsDoctor()
	printStoppedDoctor(cfg)
	path := os.Getenv("PATH")
	home, _ := os.UserHomeDir()
	inPath := strings.Contains(path, filepath.Join(home, "bin")) || strings.Contains(path, filepath.Join(home, ".local", "bin"))
	fmt.Printf("PATH has install dir (~/bin or ~/.local/bin): %v\n", inPath)
	fmt.Println("CGO_ENABLED:", os.Getenv("CGO_ENABLED"))
	for name, p := range cfg.Projects {
		if _, err := os.Stat(p); err != nil {
			fmt.Printf("project %s: MISSING %s\n", name, p)
		} else {
			fmt.Printf("project %s: %s\n", name, config.CanonPath(p))
		}
	}
	out, _ := exec.Command("ps", "-ax", "-o", "pid=,command=").Output()
	for _, line := range strings.Split(string(out), "\n") {
		if strings.Contains(line, "devhub monitor") && !strings.Contains(line, "devhub daemon") {
			fmt.Println("stale process:", strings.TrimSpace(line), "(stop with: kill <pid>; daemon is the status.json writer)")
		}
	}
	procs, err := monitor.ReadPSErr()
	if err != nil {
		fmt.Println("process table:", err)
	} else {
		fmt.Printf("process table: %d rows\n", len(procs))
	}
	if stderr := monitor.LastPSStderr(); stderr != "" {
		fmt.Println("ps stderr:", stderr)
	}
	printTmuxBindingCheck(cfg)
	printClipboardDoctor()
	printRecencyHooks()
	printHotkeyDoctor(cfg)
}

func printClipboardDoctor() {
	path := core.PbcopyPath()
	if _, err := os.Stat(path); err != nil {
		fmt.Println("clipboard: pbcopy not found")
		return
	}
	cli := tmuxCLI()
	keys, err := cli.ListKeys("copy-mode-vi")
	if err != nil {
		fmt.Println("clipboard: MouseDragEnd1Pane is not copy-pipe")
		fmt.Println("  hint: run 'dev reload'")
		return
	}
	dragOK := false
	for _, line := range strings.Split(keys, "\n") {
		if !strings.Contains(line, "MouseDragEnd1Pane") {
			continue
		}
		if strings.Contains(line, "copy-pipe") {
			dragOK = true
			break
		}
	}
	if !dragOK {
		fmt.Println("clipboard: MouseDragEnd1Pane is not copy-pipe")
		fmt.Println("  hint: run 'dev reload'")
		return
	}
	fmt.Printf("clipboard: ok (pbcopy %s)\n", path)
}

func printRecencyHooks() {
	cli := tmuxCLI()
	names := []string{"after-select-window", "client-session-changed"}
	var problems []string
	for _, n := range names {
		out, err := cli.ShowHooks(n)
		if err != nil || strings.TrimSpace(out) == "" {
			problems = append(problems, n+" missing")
			continue
		}
		if !strings.Contains(out, "touch") {
			problems = append(problems, n+" missing touch")
		} else if !strings.Contains(out, " touch\"") {
			// run-shell runs only its first argument; touch must sit inside the quoted command.
			problems = append(problems, n+" BROKEN (touch dropped, would loop)")
		}
		if strings.Contains(out, "#{") {
			problems = append(problems, n+" still has #{")
		}
	}
	if len(problems) == 0 {
		fmt.Println("recency hooks: ok")
		return
	}
	fmt.Println("recency hooks:")
	for _, p := range problems {
		fmt.Println("  -", p)
	}
	fmt.Println("  hint: run 'dev reload'")
}

func printHotkeyDoctor(cfg *config.Config) {
	helper, err := hotkey.FindHelper()
	if err != nil {
		fmt.Println("hotkey helper:", err)
		fmt.Println("  hint: make hotkey && make install, then 'dev hotkey install'")
		return
	}
	fmt.Println("hotkey helper:", helper)
	fmt.Println(hotkey.FormatHelperSignature(helper))
	fmt.Println("hotkey enabled:", cfg.Hotkey.On())
	running := hotkey.Running()
	fmt.Println("hotkey launchd running:", running)
	label := hotkey.TrustLabel(cfg.HotkeyStatePath())
	fmt.Println("hotkey accessibility:", label)
	ok, terr := hotkey.HelperCheckTrust(helper)
	if terr != nil {
		fmt.Println("hotkey check-trust:", terr)
	} else {
		fmt.Println("hotkey check-trust:", ok)
	}
	fmt.Println(hotkey.FormatClientLookup())
	if hint := hotkey.TrustHint(running, label, ok, terr); hint != "" {
		fmt.Println(hint)
		return
	}
	if label == "true" || ok {
		return
	}
	fmt.Println("  System Settings → Privacy & Security → Accessibility")
	fmt.Println("  (event tap may also need Privacy & Security → Input Monitoring)")
}

func printViewsDoctor() {
	cli := tmuxCLI()
	ss, err := cli.ListSessions()
	if err != nil {
		fmt.Println("views: (tmux list-sessions failed:", err.Error()+")")
		return
	}
	clients, _ := cli.ListClients()
	n := 0
	var detached []string
	for _, s := range ss {
		if !tmux.IsView(s.Name) {
			continue
		}
		n++
		if !s.Attached {
			detached = append(detached, s.Name)
		}
	}
	fmt.Printf("views: %d (clients: %d)\n", n, len(clients))
	for _, name := range detached {
		fmt.Println("  -", name, "has no attached client")
	}
}

func printTmuxBindingCheck(cfg *config.Config) {
	cli := tmuxCLI()
	keys, err := cli.ListKeys("prefix")
	if err != nil {
		fmt.Println("tmux bindings: no -L devhub server (" + err.Error() + ")")
		fmt.Println("  hint: run 'dev reload' after attaching")
		return
	}
	missing := core.MissingPrefixBindings(keys)
	prefix, perr := cli.ShowOption("prefix")
	if perr == nil && prefix != "" && prefix != config.DefaultPrefix && (cfg == nil || prefix != cfg.Prefix) {
		want := config.DefaultPrefix
		if cfg != nil && cfg.Prefix != "" {
			want = cfg.Prefix
		}
		missing = append([]string{"prefix option want " + want + " got " + prefix}, missing...)
	}
	if len(missing) == 0 {
		fmt.Println("tmux bindings: ok (sourced ~/.devhub/tmux.conf)")
		return
	}
	fmt.Println("tmux bindings: missing")
	for _, m := range missing {
		fmt.Println("  -", m)
	}
	fmt.Println("  hint: run 'dev reload'")
}

func tmuxCLI() *tmux.CLI {
	return tmux.New()
}

func tmuxparse(v string) (int, int, error) {
	return tmux.ParseVersion(v)
}

func newExecEnvCmd() *cobra.Command {
	var id int64
	cmd := &cobra.Command{
		Use:    "exec-env",
		Short:  "Inject resolved secrets and exec a command",
		Hidden: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if id == 0 {
				return fmt.Errorf("--id is required")
			}
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			if err := daemon.Ensure(cfg); err != nil {
				return err
			}
			c := client.Unix(cfg, "exec-env")
			p, err := c.ExecPayload(id)
			if err != nil {
				return err
			}
			for k, v := range p.Env {
				_ = os.Setenv(k, v)
			}
			argv := p.Argv
			if len(args) > 0 {
				argv = args
			}
			if len(argv) == 0 {
				return fmt.Errorf("no command stored for session %d", id)
			}
			bin, err := exec.LookPath(argv[0])
			if err != nil {
				bin = argv[0]
			}
			return syscall.Exec(bin, argv, os.Environ())
		},
	}
	cmd.Flags().Int64Var(&id, "id", 0, "session id")
	return cmd
}

func newReloadCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "reload",
		Short: "Reload tmux keybindings into -L devhub",
		RunE: withServiceOpt(false, func(svc *core.Service, args []string) error {
			if err := svc.ApplyTmuxConf(); err != nil {
				return err
			}
			_ = svc.Reconcile()
			n := core.CountBindKeys(core.RenderTmuxConf(svc.Cfg, svc.Executable()))
			fmt.Printf("reloaded %d bindings into running server\n", n)
			return nil
		}),
	}
}

func printStoppedDoctor(cfg *config.Config) {
	ttl := cfg.StoppedTTLDuration()
	ttlS := core.FormatStoppedAge(ttl)
	path := cfg.DBPath()
	if _, err := os.Stat(path); err != nil {
		fmt.Printf("stopped sessions: 0 (ttl %s)\n", ttlS)
		return
	}
	db, err := registry.Open(path)
	if err != nil {
		fmt.Printf("stopped sessions: 0 (ttl %s)\n", ttlS)
		return
	}
	defer db.Close()
	rows, err := db.List(true)
	if err != nil {
		fmt.Printf("stopped sessions: 0 (ttl %s)\n", ttlS)
		return
	}
	n := 0
	var oldest *int64
	now := time.Now()
	for _, r := range rows {
		if r.Status != registry.StatusStopped && r.Status != registry.StatusExited {
			continue
		}
		n++
		if r.StoppedAt != nil && (oldest == nil || *r.StoppedAt < *oldest) {
			oldest = r.StoppedAt
		}
	}
	if n == 0 {
		fmt.Printf("stopped sessions: 0 (ttl %s)\n", ttlS)
		return
	}
	if oldest == nil {
		fmt.Printf("stopped sessions: %d (ttl %s)\n", n, ttlS)
		return
	}
	ago := core.FormatStoppedAge(now.Sub(time.Unix(*oldest, 0)))
	fmt.Printf("stopped sessions: %d (oldest %s, ttl %s)\n", n, ago, ttlS)
}

func printV3Doctor() {
	name := e2eRuntime()
	if err := e2e.Ping(); err != nil {
		fmt.Printf("docker: %s installed but not running (%s)\n", name, err)
	} else {
		fmt.Println("docker:", name)
	}
	if path, err := exec.LookPath("gcloud"); err == nil {
		fmt.Println("gcloud:", path)
	} else {
		fmt.Println("gcloud: not found")
	}
	cmd := exec.Command("gcloud", "auth", "application-default", "print-access-token")
	out, err := cmd.CombinedOutput()
	if err != nil {
		fmt.Println("ADC: missing (gcloud auth application-default login)")
	} else if len(strings.TrimSpace(string(out))) > 0 {
		fmt.Println("ADC: ok")
	}
	if _, err := exec.LookPath("terminal-notifier"); err == nil {
		fmt.Println("terminal-notifier: ok (click-to-focus enabled)")
	} else {
		fmt.Println("terminal-notifier: not found (osascript fallback, no click-through)")
	}
	if _, err := exec.LookPath("op"); err == nil {
		fmt.Println("1Password CLI: ok")
	} else {
		fmt.Println("1Password CLI: not installed")
	}
	if _, err := exec.LookPath("security"); err == nil {
		fmt.Println("Keychain (security CLI): ok, service=devhub")
	} else {
		fmt.Println("Keychain: security CLI not found")
	}
}

func e2eRuntime() string {
	return e2e.DetectRuntime()
}
