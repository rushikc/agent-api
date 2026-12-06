package cli

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/rushikesh/devhub/internal/config"
	"github.com/rushikesh/devhub/internal/core"
	"github.com/rushikesh/devhub/internal/daemon"
	"github.com/rushikesh/devhub/internal/janitor"
	"github.com/rushikesh/devhub/internal/monitor"
	"github.com/rushikesh/devhub/internal/profile"
	"github.com/rushikesh/devhub/internal/registry"
	"github.com/rushikesh/devhub/internal/tmux"
	"github.com/rushikesh/devhub/internal/ui"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

func Execute() {
	root := newRoot()
	if len(os.Args) > 1 && !strings.HasPrefix(os.Args[1], "-") {
		if _, _, err := root.Find(os.Args[1:]); err != nil {
			err = dispatchScript(os.Args[1:])
			if err == nil {
				return
			}
			if !errors.Is(err, errNoScript) {
				fmt.Fprintln(os.Stderr, binName()+":", err)
				os.Exit(1)
			}
		}
	}
	if err := root.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, binName()+":", err)
		os.Exit(1)
	}
}

var errNoScript = errors.New("no script")

// dispatchScript runs a saved shortcut when args[0] is not a built-in command.
func dispatchScript(args []string) error {
	if len(args) == 0 {
		return errNoScript
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	script, ok := cfg.Scripts[args[0]]
	if !ok || strings.TrimSpace(script.Command) == "" {
		return errNoScript
	}
	if len(args) != 1 {
		return fmt.Errorf("%s does not take arguments", args[0])
	}
	return withService(func(svc *core.Service, _ []string) error {
		return svc.RunScript(args[0])
	})(nil, nil)
}

func newRoot() *cobra.Command {
	cmd := &cobra.Command{
		Use:           binName(),
		Short:         "Manage terminal sessions from one place",
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			withCaller("cli")
			if !interactiveTTY() {
				// Hooks, run-shell and scripts must never switch clients or start daemons.
				fmt.Fprintln(os.Stderr, "devhub: no terminal; run a subcommand (see devhub --help)")
				return nil
			}
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			_ = daemon.Ensure(cfg)
			svc, err := core.Open()
			if err != nil {
				return err
			}
			defer svc.Close()
			return svc.EnsureMain()
		},
	}
	cmd.AddCommand(
		newNewCmd(),
		newAddScriptCmd(),
		newShadowCmd(),
		newLsCmd(),
		newPeekCmd(),
		newAttachCmd(),
		newKillCmd(),
		newRestartCmd(),
		newPickerCmd(),
		newPanelCmd(),
		newShadowsCmd(),
		newTopCmd(),
		newProjectsUICmd(),
		newProjectCmd(),
		newScanCmd(),
		newScanUICmd(),
		newStatusCmd(),
		newMonitorCmd(),
		newJumpCmd(),
		newShellCmd(),
		newPruneCmd(),
		newDoctorCmd(),
		newDaemonCmd(),
		newMCPCmd(),
		newSkillsCmd(),
		newRulesCmd(),
		newUpCmd(),
		newDownCmd(),
		newInitCmd(),
		newProfileCmd(),
		newPortCmd(),
		newPortsCmd(),
		newFreeCmd(),
		newOrphansCmd(),
		newJanitorUICmd(),
		newSkillsUICmd(),
		newUpdownUICmd(),
		newGCPCmd(),
		newE2ECmd(),
		newSecretsCmd(),
		newAlertsCmd(),
		newGCPUICmd(),
		newE2EUICmd(),
		newAlertsUICmd(),
		newReloadCmd(),
		newHotkeyCmd(),
		newExecEnvCmd(),
		newTouchCmd(),
	)
	return cmd
}

func withService(fn func(*core.Service, []string) error) func(*cobra.Command, []string) error {
	return withServiceOpt(true, fn)
}

func withServiceOpt(needTmux bool, fn func(*core.Service, []string) error) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		if os.Getenv("DEVHUB_CALLER") == "" {
			withCaller("cli")
		}
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		if err := daemon.Ensure(cfg); err != nil {
			return err
		}
		svc, err := core.Open()
		if err != nil {
			return err
		}
		defer svc.Close()
		c := tryDaemon(cfg)
		if c == nil {
			return fmt.Errorf("daemon is not running")
		}
		svc.Remote = c
		_ = svc.ApplyTmuxConf()
		if needTmux {
			if err := svc.Tmux.EnsureServer(); err != nil {
				return err
			}
		}
		return fn(svc, args)
	}
}

func newAddScriptCmd() *cobra.Command {
	var name string
	var cmd *cobra.Command
	cmd = &cobra.Command{
		Use:   "add-script <command>",
		Short: "Save a command to run later in a named terminal",
		Args:  cobra.MinimumNArgs(1),
		RunE: withService(func(svc *core.Service, args []string) error {
			command := strings.Join(args, " ")
			if name == "" {
				if !interactiveTTY() {
					return fmt.Errorf("pass --name when stdin is not a terminal")
				}
				fmt.Fprint(os.Stdout, "shortcut name: ")
				line, err := bufio.NewReader(os.Stdin).ReadString('\n')
				if err != nil {
					return err
				}
				name = strings.TrimSpace(line)
			}
			if err := scriptNameAllowed(cmd.Root(), name); err != nil {
				return err
			}
			cwd, err := os.Getwd()
			if err != nil {
				return err
			}
			if err := svc.SaveScript(name, command, cwd); err != nil {
				return err
			}
			fmt.Printf("saved %s: %s\n", name, strings.TrimSpace(command))
			return nil
		}),
	}
	cmd.Flags().StringVar(&name, "name", "", "shortcut name (skips the prompt)")
	return cmd
}

func scriptNameAllowed(root *cobra.Command, name string) error {
	if err := core.ValidScriptName(name); err != nil {
		return err
	}
	if root == nil {
		return nil
	}
	if _, _, err := root.Find([]string{name}); err == nil {
		return fmt.Errorf("%q is a dev command", name)
	}
	return nil
}

func newNewCmd() *cobra.Command {
	var project, name string
	cmd := &cobra.Command{
		Use:   "new",
		Short: "Create a new active terminal",
		RunE: withService(func(svc *core.Service, args []string) error {
			sess, err := svc.NewActive(project, name)
			if err != nil {
				return err
			}
			fmt.Printf("created %s/%s (%s)\n", sess.Project, sess.Name, sess.TmuxTarget)
			return nil
		}),
	}
	cmd.Flags().StringVar(&project, "project", "", "project name")
	cmd.Flags().StringVar(&name, "name", "", "window name (default next vN)")
	return cmd
}

func newShadowCmd() *cobra.Command {
	var name, restart string
	cmd := &cobra.Command{
		Use:   "shadow <project> -- <command...>",
		Short: "Start a background (shadow) process",
		Args:  cobra.MinimumNArgs(1),
		RunE: withService(func(svc *core.Service, args []string) error {
			project := args[0]
			command := args[1:]
			sess, err := svc.NewShadowIn(project, name, "", command, nil, 0, restart)
			if err != nil {
				return err
			}
			fmt.Printf("shadow %s/%s started (%s)\n", sess.Project, sess.Name, sess.Command)
			return nil
		}),
	}
	cmd.Flags().StringVar(&name, "name", "", "shadow name")
	cmd.Flags().StringVar(&restart, "restart", "", "on-failure|always")
	return cmd
}

func newLsCmd() *cobra.Command {
	var all, asJSON bool
	cmd := &cobra.Command{
		Use:   "ls",
		Short: "List sessions",
		RunE: withService(func(svc *core.Service, args []string) error {
			rows, err := svc.List(all)
			if err != nil {
				return err
			}
			if asJSON {
				return printJSON(rows)
			}
			var ports []janitor.Port
			if dbRows, err := svc.DB.List(true); err == nil {
				ports, _ = janitor.ListPorts(dbRows, nil)
			}
			byRef := map[string][]int{}
			for _, p := range ports {
				if p.Project == "" || p.Name == "" {
					continue
				}
				key := p.Project + "/" + p.Name
				byRef[key] = append(byRef[key], p.Port)
			}
			var out [][]string
			for _, r := range rows {
				s := r.Session
				cpu := monitor.FormatCPUPct(r.CPUPct)
				out = append(out, []string{s.Project, s.Name, string(s.Kind), string(s.Status), cpu, formatRSS(r.RSSBytes), monitor.FormatListenPorts(byRef[s.Project+"/"+s.Name]), s.Command})
			}
			return printTable(os.Stdout, []string{"PROJECT", "NAME", "KIND", "STATUS", "CPU%", "RSS", "PORTS", "COMMAND"}, out)
		}),
	}
	cmd.Flags().BoolVar(&all, "all", false, "include exited sessions")
	cmd.Flags().BoolVar(&asJSON, "json", false, "raw JSON")
	return cmd
}

func formatRSS(n uint64) string {
	if n >= 1024*1024*1024 {
		return fmt.Sprintf("%.1fGB", float64(n)/(1024*1024*1024))
	}
	if n >= 1024*1024 {
		return fmt.Sprintf("%.0fMB", float64(n)/(1024*1024))
	}
	if n >= 1024 {
		return fmt.Sprintf("%.0fKB", float64(n)/1024)
	}
	return fmt.Sprintf("%dB", n)
}

func newPeekCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "peek <name>",
		Short: "Show the last 200 lines of a shadow pane",
		Args:  cobra.ExactArgs(1),
		RunE: withService(func(svc *core.Service, args []string) error {
			out, err := svc.Peek(args[0])
			if err != nil {
				return err
			}
			fmt.Print(out)
			if !strings.HasSuffix(out, "\n") {
				fmt.Println()
			}
			return nil
		}),
	}
}

func newAttachCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "attach <name>",
		Short: "Switch to a terminal window",
		Args:  cobra.ExactArgs(1),
		RunE: withService(func(svc *core.Service, args []string) error {
			return svc.Attach(args[0])
		}),
	}
}

func newKillCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "kill <name>",
		Short: "Kill a terminal",
		Args:  cobra.ExactArgs(1),
		RunE: withService(func(svc *core.Service, args []string) error {
			return svc.Kill(args[0])
		}),
	}
}

func newPruneCmd() *cobra.Command {
	var dry bool
	cmd := &cobra.Command{
		Use:   "prune",
		Short: "Delete stopped and exited sessions now",
		RunE: withService(func(svc *core.Service, args []string) error {
			rows, err := svc.PruneStoppedNow(dry)
			if err != nil {
				return err
			}
			if dry {
				for _, s := range rows {
					fmt.Printf("%s/%s %s\n", s.Project, s.Name, s.Status)
				}
				fmt.Printf("would prune %d\n", len(rows))
				return nil
			}
			fmt.Printf("pruned %d\n", len(rows))
			return nil
		}),
	}
	cmd.Flags().BoolVar(&dry, "dry-run", false, "list what would be deleted")
	return cmd
}

func newRestartCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "restart <name>",
		Short: "Restart a shadow (or command) in the same cwd",
		Args:  cobra.ExactArgs(1),
		RunE: withService(func(svc *core.Service, args []string) error {
			return svc.Restart(args[0])
		}),
	}
}

func newPanelCmd() *cobra.Command {
	var from, client string
	run := withService(func(svc *core.Service, args []string) error {
		withCaller("tui")
		_ = svc.Reconcile()
		from, client = ui.ResolvePanelContext(svc.Tmux, from, client)
		return ui.RunPanel(svc, from, client)
	})
	cmd := &cobra.Command{
		Use:   "panel",
		Short: "Unified session, project, scan, and action popup",
		Long: `Unified session, project, scan, and action popup.

Keys:
  ←/→ or tab switch   switch tabs (sessions, projects, scan, actions)
  ↑/↓                 move
  enter               open session / create new project session
  d                   delete
  esc                 close

h/l also switch tabs when the filter is empty. Typing still filters.
Enter on a project always creates a new vN session (same as dev new --project).`,
		RunE: func(cmd *cobra.Command, args []string) error {
			err := run(cmd, args)
			if err != nil {
				holdPanelFailure(err)
			}
			return err
		},
	}
	cmd.SetFlagErrorFunc(func(c *cobra.Command, err error) error {
		holdPanelFailure(err)
		return err
	})
	cmd.Flags().StringVar(&from, "from", "", "tmux target of the calling window")
	cmd.Flags().StringVar(&client, "client", "", "tmux client name for the panel pid file")
	return cmd
}

func parsePanelFlags(args []string) (from, client string, err error) {
	cmd := newPanelCmd()
	if err := cmd.ParseFlags(args); err != nil {
		return "", "", err
	}
	from, err = cmd.Flags().GetString("from")
	if err != nil {
		return "", "", err
	}
	client, err = cmd.Flags().GetString("client")
	return from, client, err
}

func holdPanelFailure(err error) {
	if err == nil {
		return
	}
	msg := err.Error()
	if cfg, e := config.Load(); e == nil {
		appendPanelLog(cfg.PanelLogPath(), msg)
	}
	if os.Getenv("TMUX") == "" {
		return
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return
	}
	fmt.Fprintf(os.Stderr, "%s\nPress any key to close.\n", msg)
	var b [1]byte
	_, _ = os.Stdin.Read(b[:])
}

func appendPanelLog(path, msg string) {
	if path == "" || msg == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = fmt.Fprintf(f, "%s %s\n", time.Now().Format(time.RFC3339), msg)
}

func newTouchCmd() *cobra.Command {
	return &cobra.Command{
		Use:    "touch [target]",
		Short:  "Record last-used time for a tmux target",
		Hidden: true,
		Args:   cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			runTouch(args)
			return nil
		},
	}
}

func runTouch(args []string) {
	cfg, err := config.Load()
	if err != nil {
		return
	}
	target := ""
	if len(args) == 1 {
		target = args[0]
	} else if os.Getenv("TMUX") != "" {
		out, err := tmux.New().DisplayFormat("#{session_name}|#{window_id}")
		sess, win, ok := tmux.SplitPipe2(out)
		if err != nil || !ok {
			msg := "detect target"
			if err != nil {
				msg = err.Error()
			} else {
				msg = "bad display-message " + out
			}
			appendPanelLog(cfg.TouchLogPath(), msg)
			return
		}
		target = sess + ":" + win
	} else {
		appendPanelLog(cfg.TouchLogPath(), "no target and not in tmux")
		return
	}
	canon, ok := tmux.CanonicalTarget(target)
	if !ok {
		return
	}
	target = canon
	db, err := registry.Open(cfg.DBPath())
	if err != nil {
		appendPanelLog(cfg.TouchLogPath(), err.Error())
		return
	}
	defer db.Close()
	if err := db.TouchTarget(target); err != nil {
		appendPanelLog(cfg.TouchLogPath(), err.Error())
	}
}

func newPickerCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "picker",
		Short: "Fuzzy picker for active terminals",
		RunE: withService(func(svc *core.Service, args []string) error {
			withCaller("tui")
			_ = svc.Reconcile()
			return ui.RunPicker(svc)
		}),
	}
}

func newShadowsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "shadows",
		Short: "Shadow process UI",
		RunE: withService(func(svc *core.Service, args []string) error {
			withCaller("tui")
			_ = svc.Reconcile()
			return ui.RunShadows(svc)
		}),
	}
}

func newTopCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "top",
		Short: "Live CPU and RAM table",
		RunE: withService(func(svc *core.Service, args []string) error {
			withCaller("tui")
			_ = svc.Reconcile()
			return ui.RunTop(svc)
		}),
	}
}

func newProjectsUICmd() *cobra.Command {
	return &cobra.Command{
		Use:   "projects",
		Short: "Project switcher",
		RunE: withService(func(svc *core.Service, args []string) error {
			withCaller("tui")
			return ui.RunProjects(svc)
		}),
	}
}

func newProjectCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "project",
		Short: "Manage projects",
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "add <name> <path>",
		Short: "Register a project directory",
		Args:  cobra.ExactArgs(2),
		RunE: withServiceOpt(false, func(svc *core.Service, args []string) error {
			if err := svc.AddProject(args[0], args[1]); err != nil {
				return err
			}
			fmt.Printf("added project %s -> %s\n", args[0], svc.Cfg.Projects[args[0]])
			return nil
		}),
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "ls",
		Short: "List projects",
		RunE: withServiceOpt(false, func(svc *core.Service, args []string) error {
			if len(svc.Cfg.Projects) == 0 {
				fmt.Println("no projects (devhub project add <name> <path>)")
				return nil
			}
			var rows [][]string
			for n, p := range svc.Cfg.Projects {
				mark := ""
				if _, err := os.Stat(p); err != nil {
					mark = " (missing)"
				}
				rows = append(rows, []string{n, p + mark})
			}
			return printTable(os.Stdout, []string{"NAME", "PATH"}, rows)
		}),
	})
	var yes bool
	rm := &cobra.Command{
		Use:   "rm <name>",
		Short: "Unregister a project",
		Args:  cobra.ExactArgs(1),
		RunE: withService(func(svc *core.Service, args []string) error {
			return projectRm(svc, args[0], yes)
		}),
	}
	rm.Flags().BoolVarP(&yes, "yes", "y", false, "do not confirm")
	cmd.AddCommand(rm)
	var mvYes bool
	mv := &cobra.Command{
		Use:   "mv <name> <new-path>",
		Short: "Move a project's path",
		Args:  cobra.ExactArgs(2),
		RunE: withService(func(svc *core.Service, args []string) error {
			return projectMv(svc, args[0], args[1], mvYes)
		}),
	}
	mv.Flags().BoolVarP(&mvYes, "yes", "y", false, "do not confirm")
	cmd.AddCommand(mv)
	return cmd
}

func confirmYes(prompt string, yes bool) bool {
	if yes {
		return true
	}
	fmt.Printf("%s [y/N] ", prompt)
	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	line = strings.ToLower(strings.TrimSpace(line))
	return line == "y" || line == "yes"
}

func projectRm(svc *core.Service, name string, yes bool) error {
	if _, err := svc.Cfg.ProjectPath(name); err != nil {
		if svc.Cfg.Projects[name] == "" {
			return err
		}
	}
	if !confirmYes("remove project "+name+" and stop its sessions?", yes) {
		return fmt.Errorf("aborted")
	}
	_ = profile.Down(svc, name, true)
	if err := svc.RemoveProject(name, false); err != nil {
		return err
	}
	fmt.Println("removed", name)
	return nil
}

func projectMv(svc *core.Service, name, dest string, yes bool) error {
	if !confirmYes("move project "+name+" to "+dest+" (tmux sessions will be recreated)?", yes) {
		return fmt.Errorf("aborted")
	}
	if err := svc.MoveProject(name, dest); err != nil {
		return err
	}
	_ = profile.Down(svc, name, true)
	fmt.Printf("moved %s -> %s\n", name, svc.Cfg.Projects[name])
	return nil
}

func newStatusCmd() *cobra.Command {
	var short bool
	var session, window string
	cmd := &cobra.Command{
		Use:    "status",
		Short:  "Print cached resource snapshot",
		Hidden: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, err := core.Open()
			if err != nil {
				if short {
					fmt.Print("0 active | 0 shadow | 0.0% | 0 B")
					return nil
				}
				return err
			}
			defer svc.Close()
			snap, err := monitor.ReadSnapshot(svc.Cfg.StatusPath())
			if err != nil {
				snap = monitor.Snapshot{}
			}
			line := monitor.FormatShort(snap)
			if svc.Cfg.StatusPortsOn() {
				if session == "" || window == "" {
					if os.Getenv("TMUX") != "" {
						out, err := tmux.New().DisplayFormat("#{session_name}|#{window_name}")
						sess, win, ok := tmux.SplitPipe2(out)
						if err == nil && ok {
							if session == "" {
								session = sess
							}
							if window == "" {
								window = win
							}
						}
					}
				}
				if session != "" {
					if seg := monitor.FormatWindowPorts(snap, session, window); seg != "" {
						line += " " + seg
					}
				}
			}
			if short {
				fmt.Print(line)
				return nil
			}
			fmt.Printf("%s\n", line)
			return nil
		},
	}
	cmd.Flags().BoolVar(&short, "short", false, "one-line status for tmux")
	cmd.Flags().StringVar(&session, "session", "", "tmux session name for port segment")
	cmd.Flags().StringVar(&window, "window", "", "tmux window name for port segment")
	return cmd
}

func newMonitorCmd() *cobra.Command {
	return &cobra.Command{
		Use:    "monitor",
		Short:  "Background sampler (writes status.json)",
		Hidden: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, err := core.Open()
			if err != nil {
				return err
			}
			defer svc.Close()
			return daemon.Run(svc.Cfg, svc)
		},
	}
}

func newJumpCmd() *cobra.Command {
	var session string
	cmd := &cobra.Command{
		Use:    "jump <n>",
		Short:  "Jump to vN of the current project",
		Hidden: true,
		Args:   cobra.ExactArgs(1),
		RunE: withService(func(svc *core.Service, args []string) error {
			n, err := core.ParseJumpN(args[0])
			if err != nil {
				return err
			}
			return svc.Jump(n, session)
		}),
	}
	cmd.Flags().StringVar(&session, "session", "", "tmux session name")
	return cmd
}

// interactiveTTY reports whether both stdin and stdout are terminals.
var interactiveTTY = func() bool {
	return term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))
}
