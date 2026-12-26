package core

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/rushikesh/devhub/internal/client"
	"github.com/rushikesh/devhub/internal/config"
	"github.com/rushikesh/devhub/internal/monitor"
	"github.com/rushikesh/devhub/internal/registry"
	"github.com/rushikesh/devhub/internal/tmux"
)

// Service is the session API used by the CLI, TUI, and (in v2) an HTTP layer.
type Service struct {
	Cfg        *config.Config
	Tmux       tmux.Client
	DB         *registry.DB
	Sampler    *monitor.Sampler
	ResolveEnv func(project string, extra map[string]string) map[string]string
	ProfileEnv func(project string) map[string]string
	Publish    func(kind, target, project string, payload map[string]any)
	Remote     *client.Client
	Client     string
	exe        string
}

func Open() (*Service, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	db, err := registry.Open(cfg.DBPath())
	if err != nil {
		return nil, err
	}
	cli := tmux.New()
	return &Service{
		Cfg:     cfg,
		Tmux:    cli,
		DB:      db,
		Sampler: monitor.NewSampler(nil),
	}, nil
}

func (s *Service) Close() error {
	if s.DB != nil {
		return s.DB.Close()
	}
	return nil
}

func (s *Service) Executable() string {
	if s.exe != "" {
		return s.exe
	}
	exe, err := os.Executable()
	if err != nil {
		return "devhub"
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	if filepath.Base(exe) == "dev" {
		sibling := filepath.Join(filepath.Dir(exe), "devhub")
		if _, err := os.Stat(sibling); err == nil {
			exe = sibling
		}
	}
	s.exe = exe
	return exe
}

func (s *Service) projectEnv(project string) map[string]string {
	return s.publicEnv(project)
}

func (s *Service) publicEnv(project string) map[string]string {
	return map[string]string{
		"DEVHUB_PROJECT": project,
		"DEVHUB_COLOR":   s.Cfg.ColorFor(project),
	}
}

func (s *Service) EnvFor(project string, extra map[string]string) map[string]string {
	env := s.publicEnv(project)
	for k, v := range extra {
		env[k] = v
	}
	if s.ResolveEnv != nil {
		return s.ResolveEnv(project, env)
	}
	return env
}

func (s *Service) wrapCommand(id int64, cmd []string) []string {
	if id == 0 {
		return cmd
	}
	return []string{s.Executable(), "exec-env", "--id", strconv.FormatInt(id, 10)}
}

type ExecPayload struct {
	Env  map[string]string `json:"env"`
	Argv []string          `json:"argv"`
}

func (s *Service) ExecEnv(id int64) (map[string]string, error) {
	p, err := s.ExecPayload(id)
	if err != nil {
		return nil, err
	}
	return p.Env, nil
}

func (s *Service) ExecPayload(id int64) (ExecPayload, error) {
	sess, err := s.Get(id)
	if err != nil {
		return ExecPayload{}, err
	}
	extra := map[string]string{}
	if s.ProfileEnv != nil {
		for k, v := range s.ProfileEnv(sess.Project) {
			extra[k] = v
		}
	}
	return ExecPayload{Env: s.EnvFor(sess.Project, extra), Argv: ParseArgv(sess)}, nil
}

func (s *Service) Emit(kind, target, project string, payload map[string]any) {
	if s != nil && s.Publish != nil {
		s.Publish(kind, target, project, payload)
	}
}

func Caller() string {
	if v := strings.TrimSpace(os.Getenv("DEVHUB_CALLER")); v != "" {
		return v
	}
	return "cli"
}

func (s *Service) Audit(caller, action, target, result string) {
	if s.DB == nil {
		return
	}
	_ = s.DB.Audit(caller, action, target, result)
}

func (s *Service) Get(id int64) (registry.Session, error) {
	return s.DB.Get(id)
}

func (s *Service) PeekLines(ref string, lines int) (string, error) {
	if lines == 0 {
		lines = 200
	}
	sess, err := s.Lookup(ref)
	if err != nil {
		if id, e2 := strconv.ParseInt(ref, 10, 64); e2 == nil {
			sess, err = s.Get(id)
		}
		if err != nil {
			return "", err
		}
	}
	if sess.TmuxTarget == "" {
		return "", fmt.Errorf("%s has no tmux pane", ref)
	}
	start := -lines
	return s.Tmux.CapturePane(sess.TmuxTarget, start)
}

func (s *Service) Send(ref, keys string, force bool) error {
	sess, err := s.lookupRef(ref)
	if err != nil {
		return err
	}
	if sess.Kind == registry.KindShadow && !force {
		return fmt.Errorf("refusing send-keys to shadow %s (pass force=true)", ref)
	}
	if sess.TmuxTarget == "" {
		return fmt.Errorf("no tmux pane")
	}
	return s.Tmux.SendKeys(sess.TmuxTarget, keys)
}

func (s *Service) lookupRef(ref string) (registry.Session, error) {
	if id, err := strconv.ParseInt(ref, 10, 64); err == nil {
		if sess, err := s.Get(id); err == nil {
			return sess, nil
		}
	}
	return s.Lookup(ref)
}

func (s *Service) decorateSession(session, project, cwd string) {
	_ = cwd
	env := s.projectEnv(project)
	for k, v := range env {
		if err := s.Tmux.SetEnvironment(session, k, v); err != nil {
			log.Printf("devhub: decorate %s: %v", session, err)
		}
	}
	if err := s.Tmux.SetUserOption(session, "@project", project); err != nil {
		log.Printf("devhub: decorate %s: %v", session, err)
	}
	if err := s.Tmux.SetUserOption(session, "@color", env["DEVHUB_COLOR"]); err != nil {
		log.Printf("devhub: decorate %s: %v", session, err)
	}
}

func (s *Service) Reconcile() error {
	panes, err := s.Tmux.ListPanes()
	if err != nil {
		return err
	}
	if err := s.DB.Reconcile(panes); err != nil {
		return err
	}
	s.cleanupTmux()
	return nil
}

const strayViewAge = time.Minute

func (s *Service) cleanupTmux() {
	if s == nil || s.Tmux == nil {
		return
	}
	ss, err := s.Tmux.ListSessions()
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-strayViewAge)
	for _, sess := range ss {
		if tmux.IsNumericName(sess.Name) {
			log.Printf("devhub: removing stray session %q", sess.Name)
			_ = s.Tmux.KillSession(sess.Name)
			continue
		}
		stale := sess.Activity.IsZero() || sess.Activity.Before(cutoff)
		if !sess.Attached && stale {
			if tmux.IsView(sess.Name) {
				_ = s.Tmux.KillSession(sess.Name)
				continue
			}
			flag, err := s.Tmux.ShowUserOption(sess.Name, tmux.EphemeralFlag)
			if err == nil && flag == "1" {
				_ = s.Tmux.KillSession(sess.Name)
			}
		}
	}
}

type SessionView struct {
	Session     registry.Session
	CPUPct      float64
	RSSBytes    uint64
	PIDs        []int32
	WindowIndex int
}

func (s *Service) List(all bool) ([]SessionView, error) {
	if err := s.Reconcile(); err != nil {
		return nil, err
	}
	rows, err := s.DB.List(all)
	if err != nil {
		return nil, err
	}
	panes, _ := s.Tmux.ListPanes()
	out := make([]SessionView, 0, len(rows))
	for _, r := range rows {
		v := SessionView{Session: r, WindowIndex: -1}
		if r.Status == registry.StatusRunning {
			if r.PanePID <= 0 || !samplerAlive(s.Sampler, int32(r.PanePID)) {
				if pid := panePIDFor(r, panes); pid > 0 && pid != r.PanePID {
					r.PanePID = pid
					_ = s.DB.Update(r)
				}
			}
			if r.PanePID > 0 && s.Sampler != nil {
				sample := s.Sampler.Sample(int32(r.PanePID))
				v.CPUPct = sample.CPUPct
				v.RSSBytes = sample.RSSBytes
				v.PIDs = sample.PIDs
			}
		}
		v.Session = r
		for _, p := range panes {
			if paneMatchesSession(p, r) {
				v.WindowIndex = p.WindowIndex
				break
			}
		}
		out = append(out, v)
	}
	SortSessions(out, "")
	return out, nil
}

func samplerAlive(s *monitor.Sampler, pid int32) bool {
	if pid <= 0 {
		return false
	}
	if s == nil {
		return true
	}
	return s.Alive(pid)
}

func panePIDFor(r registry.Session, panes []tmux.Pane) int {
	for _, p := range panes {
		if paneMatchesSession(p, r) && p.PID > 0 {
			return p.PID
		}
	}
	return 0
}

func paneMatchesSession(p tmux.Pane, s registry.Session) bool {
	if p.Target == s.TmuxTarget {
		return true
	}
	wantSess := sessionNameFor(s)
	return p.Session == wantSess && p.Window == s.Name
}

func (s *Service) Lookup(ref string) (registry.Session, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return registry.Session{}, fmt.Errorf("name is required")
	}
	if project, name, ok := strings.Cut(ref, "/"); ok && project != "" && name != "" {
		sess, err := s.DB.GetByProjectName(project, name)
		if err != nil {
			return registry.Session{}, fmt.Errorf("no session %s", ref)
		}
		return sess, nil
	}
	found, err := s.DB.FindByName(ref)
	if err != nil {
		return registry.Session{}, err
	}
	if len(found) == 0 {
		return registry.Session{}, fmt.Errorf("no session named %q", ref)
	}
	if len(found) > 1 {
		var opts []string
		for _, f := range found {
			opts = append(opts, f.Project+"/"+f.Name)
		}
		return registry.Session{}, fmt.Errorf("ambiguous name %q; use one of: %s", ref, strings.Join(opts, ", "))
	}
	return found[0], nil
}

func (s *Service) NewActive(project, name string) (registry.Session, error) {
	return s.NewActiveIn(project, name, "", nil)
}

func (s *Service) NewActiveIn(project, name, cwd string, extraEnv map[string]string) (registry.Session, error) {
	project, err := s.resolveProject(project)
	if err != nil {
		return registry.Session{}, err
	}
	if cwd == "" {
		cwd, err = s.Cfg.ProjectPath(project)
		if err != nil {
			return registry.Session{}, err
		}
	}
	if name == "" {
		name, err = s.nextActiveName(project)
		if err != nil {
			return registry.Session{}, err
		}
	}
	if s.Remote != nil {
		return s.Remote.Create(map[string]any{"project": project, "name": name, "kind": "active", "cwd": cwd})
	}
	existing, existingErr := s.DB.GetByProjectName(project, name)
	if existingErr == nil && existing.Status == registry.StatusRunning {
		return existing, nil
	}
	created, err := s.ensureProjectSession(project, cwd, name, extraEnv)
	if err != nil {
		return registry.Session{}, err
	}
	sessName := tmux.ProjectSession(project)
	if !created && !windowExists(s.Tmux, sessName, name) {
		if err := s.Tmux.NewWindow(tmux.WindowOpts{
			Session: sessName, Name: name, Cwd: cwd, Env: s.publicEnv(project),
		}); err != nil {
			return registry.Session{}, err
		}
	}
	target, pid, err := s.paneInfo(sessName, name)
	if err != nil {
		s.rollbackWindow(sessName + ":" + name)
		return registry.Session{}, err
	}
	row := registry.Session{
		Project:    project,
		Name:       name,
		Kind:       registry.KindActive,
		Cwd:        cwd,
		TmuxTarget: target,
		PanePID:    pid,
		CreatedAt:  time.Now(),
		Status:     registry.StatusRunning,
	}
	if existingErr == nil && existing.ID != 0 {
		row.ID = existing.ID
		registry.ApplyStatus(&row, registry.StatusRunning, time.Now())
		if err := s.DB.Update(row); err != nil {
			s.rollbackWindow(target)
			return registry.Session{}, err
		}
		_ = s.EnsureMonitor()
		return row, nil
	}
	id, err := s.DB.Insert(row)
	if err != nil {
		s.rollbackWindow(target)
		return registry.Session{}, err
	}
	row.ID = id
	s.Audit(Caller(), "create", project+"/"+name, "ok")
	_ = s.EnsureMonitor()
	return row, nil
}

func windowExists(client tmux.Client, session, window string) bool {
	panes, err := client.ListPanes()
	if err != nil {
		return false
	}
	for _, p := range panes {
		if p.Session == session && p.Window == window && !p.Dead {
			return true
		}
	}
	return false
}

func (s *Service) ensureProjectSession(project, cwd, firstWindow string, extraEnv map[string]string) (created bool, err error) {
	sess := tmux.ProjectSession(project)
	has, err := s.Tmux.HasSession(sess)
	if err != nil {
		return false, err
	}
	if has {
		return false, nil
	}
	if firstWindow == "" {
		firstWindow = "v1"
	}
	if err := s.Tmux.NewSession(tmux.SessionOpts{
		Name: sess, Window: firstWindow, Cwd: cwd, Env: s.publicEnv(project),
	}); err != nil {
		return false, err
	}
	s.decorateSession(sess, project, cwd)
	return true, nil
}

func (s *Service) nextActiveName(project string) (string, error) {
	names, err := s.DB.NamesInProject(project, registry.KindActive)
	if err != nil {
		return "", err
	}
	used := map[string]bool{}
	for _, n := range names {
		used[n] = true
	}
	for i := 1; i < 1000; i++ {
		n := fmt.Sprintf("v%d", i)
		if !used[n] {
			return n, nil
		}
	}
	return "", fmt.Errorf("too many terminals in %s", project)
}

func (s *Service) NewShadow(project, name string, command []string) (registry.Session, error) {
	return s.NewShadowIn(project, name, "", command, nil, 0, "")
}

func (s *Service) NewShadowIn(project, name, cwd string, command []string, extraEnv map[string]string, port int, restart string) (registry.Session, error) {
	if project == "" {
		return registry.Session{}, fmt.Errorf("project is required")
	}
	if len(command) == 0 {
		return registry.Session{}, fmt.Errorf("command is required (example: devhub shadow %s -- npm run dev)", project)
	}
	var err error
	if cwd == "" {
		cwd, err = s.Cfg.ProjectPath(project)
		if err != nil {
			return registry.Session{}, err
		}
	}
	if name == "" {
		name, err = s.uniqueShadowName(project, sanitizeName(command))
		if err != nil {
			return registry.Session{}, err
		}
	}
	if s.Remote != nil {
		return s.Remote.Create(map[string]any{
			"project": project, "name": name, "kind": "shadow",
			"command": DisplayCommand(command), "argv": command, "cwd": cwd, "restart": restart,
		})
	}
	sess := tmux.ShadowSession(project)
	existing, _ := s.DB.GetByProjectName(project, name)
	if existing.ID > 0 && existing.TmuxTarget != "" {
		_ = s.Tmux.KillWindow(existing.TmuxTarget)
	}
	has, err := s.Tmux.HasSession(sess)
	if err != nil {
		return registry.Session{}, err
	}
	env := s.publicEnv(project)
	_ = extraEnv
	row := registry.Session{
		Project: project, Name: name, Kind: registry.KindShadow, Command: DisplayCommand(command),
		Cwd: cwd, CreatedAt: time.Now(), Status: registry.StatusRunning, Port: port,
		ArgvJSON: EncodeArgv(command), Restart: restart,
	}
	if existing.ID > 0 {
		row.ID = existing.ID
		row.RestartCount = existing.RestartCount
		registry.ApplyStatus(&row, registry.StatusRunning, time.Now())
		if err := s.DB.Update(row); err != nil {
			return registry.Session{}, err
		}
	} else {
		id, err := s.DB.Insert(row)
		if err != nil {
			return registry.Session{}, err
		}
		row.ID = id
	}
	cmd := s.wrapCommand(row.ID, command)
	optsWin := tmux.WindowOpts{Session: sess, Name: name, Cwd: cwd, Command: cmd, Env: env, RemainOnExit: true}
	if !has {
		if err := s.Tmux.NewSession(tmux.SessionOpts{
			Name: sess, Window: name, Cwd: cwd, Command: cmd, Env: env, RemainOnExit: true,
		}); err != nil {
			return registry.Session{}, err
		}
		s.decorateSession(sess, project, cwd)
	} else {
		if err := s.Tmux.NewWindow(optsWin); err != nil {
			return registry.Session{}, err
		}
	}
	target, pid, err := s.paneInfo(sess, name)
	if err != nil {
		s.rollbackWindow(sess + ":" + name)
		return registry.Session{}, err
	}
	row.TmuxTarget = target
	row.PanePID = pid
	if err := s.DB.Update(row); err != nil {
		s.rollbackWindow(target)
		return registry.Session{}, err
	}
	s.Audit(Caller(), "create", project+"/"+name, "ok")
	_ = s.EnsureMonitor()
	return row, nil
}

func (s *Service) uniqueShadowName(project, base string) (string, error) {
	if base == "" {
		base = "shadow"
	}
	names, err := s.DB.NamesInProject(project, registry.KindShadow)
	if err != nil {
		return "", err
	}
	used := map[string]bool{}
	for _, n := range names {
		used[n] = true
	}
	if !used[base] {
		return base, nil
	}
	for i := 2; i < 1000; i++ {
		n := fmt.Sprintf("%s-%d", base, i)
		if !used[n] {
			return n, nil
		}
	}
	return "", fmt.Errorf("could not name shadow")
}

func (s *Service) Peek(ref string) (string, error) {
	sess, err := s.Lookup(ref)
	if err != nil {
		return "", err
	}
	if s.Remote != nil && sess.ID != 0 {
		return s.Remote.Logs(sess.ID, 200)
	}
	if sess.TmuxTarget == "" {
		return "", fmt.Errorf("%s has no tmux pane", ref)
	}
	return s.Tmux.CapturePane(sess.TmuxTarget, -1000)
}

func (s *Service) sessionLive(sess registry.Session) bool {
	if sess.TmuxTarget != "" {
		if ok, err := s.Tmux.HasPane(sess.TmuxTarget); err == nil && ok {
			return true
		}
	}
	return windowExists(s.Tmux, sessionNameFor(sess), sess.Name)
}

func sessionNameFor(sess registry.Session) string {
	if sess.Kind == registry.KindShadow {
		return tmux.ShadowSession(sess.Project)
	}
	return tmux.ProjectSession(sess.Project)
}

func (s *Service) Attach(ref string) error {
	sess, err := s.Lookup(ref)
	if err != nil {
		return err
	}
	if !s.sessionLive(sess) {
		if err := s.recreateSession(sess); err != nil {
			return err
		}
		sess, err = s.Lookup(ref)
		if err != nil {
			return err
		}
	}
	target := sess.TmuxTarget
	if target == "" {
		target = sessionNameFor(sess) + ":" + sess.Name
	}
	base, window := splitTmuxTarget(target, sessionNameFor(sess), sess.Name)
	if err := s.SwitchTo(base, window, ""); err != nil {
		return err
	}
	if s.DB != nil {
		touch := sess.TmuxTarget
		if touch == "" {
			touch = base + ":" + window
		}
		if canon, ok := tmux.CanonicalTarget(touch); ok {
			touch = canon
		}
		_ = s.DB.TouchTarget(touch)
	}
	return nil
}

func splitTmuxTarget(target, fallbackSess, fallbackWin string) (base, window string) {
	base = tmux.BaseOf(fallbackSess)
	window = fallbackWin
	if target == "" {
		return base, window
	}
	sess, rest, ok := strings.Cut(target, ":")
	if !ok {
		return tmux.BaseOf(target), window
	}
	return tmux.BaseOf(sess), rest
}

func (s *Service) resolveClient(explicit string) string {
	if strings.TrimSpace(explicit) != "" {
		return explicit
	}
	if s != nil && strings.TrimSpace(s.Client) != "" {
		return s.Client
	}
	if s != nil && s.Tmux != nil && os.Getenv("TMUX") != "" {
		if name, err := s.Tmux.ClientName(); err == nil && strings.TrimSpace(name) != "" {
			return name
		}
	}
	return tmux.TTYName()
}

func (s *Service) SwitchTo(base, windowID, client string) error {
	if s == nil || s.Tmux == nil {
		return fmt.Errorf("tmux is not configured")
	}
	client = s.resolveClient(client)
	base = tmux.BaseOf(base)
	if base == "" {
		return fmt.Errorf("session is required")
	}
	view := tmux.ViewSession(base, client)
	if err := s.ensureView(base, view); err != nil {
		return err
	}
	if windowID != "" {
		if err := s.Tmux.SelectWindow(view + ":" + windowID); err != nil {
			return err
		}
	}
	return s.Tmux.SwitchClient(view, client)
}

func (s *Service) ensureView(base, view string) error {
	has, err := s.Tmux.HasSession(view)
	if err != nil {
		return err
	}
	if has {
		return nil
	}
	hasBase, err := s.Tmux.HasSession(base)
	if err != nil {
		return err
	}
	if !hasBase {
		return fmt.Errorf("no session %s", base)
	}
	if err := s.Tmux.NewSession(tmux.SessionOpts{Name: view, Group: base, DestroyUnattached: true}); err != nil {
		return err
	}
	s.copySessionOptions(base, view)
	return nil
}

func (s *Service) copySessionOptions(from, to string) {
	for _, key := range []string{"@project", "@color"} {
		val, err := s.Tmux.ShowUserOption(from, key)
		if err != nil {
			continue
		}
		_ = s.Tmux.SetUserOption(to, key, val)
	}
}

func (s *Service) EnsureMainTab(client string) error {
	client = s.resolveClient(client)
	name := tmux.ViewSession(tmux.MainSession, client)
	has, err := s.Tmux.HasSession(name)
	if err != nil {
		return err
	}
	if !has {
		home, _ := os.UserHomeDir()
		if home == "" {
			home = "."
		}
		if err := s.Tmux.NewSession(tmux.SessionOpts{
			Name:              name,
			Window:            tmux.MainWindow,
			Cwd:               home,
			DestroyUnattached: true,
		}); err != nil {
			return err
		}
		_ = s.Tmux.SetUserOption(name, "@project", "")
	}
	return s.Tmux.SwitchClient(name, client)
}

func (s *Service) recreateSession(sess registry.Session) error {
	cwd, err := s.Cfg.ProjectPath(sess.Project)
	if err != nil {
		return fmt.Errorf("project path missing: %w", err)
	}
	ref := sess.Project + "/" + sess.Name
	if len(ParseArgv(sess)) > 0 {
		if err := s.Restart(ref); err != nil {
			return fmt.Errorf("recreate %s: %w", ref, err)
		}
		return nil
	}
	if sess.Kind == registry.KindShadow {
		if err := s.recreateIdle(sess, cwd); err != nil {
			return fmt.Errorf("recreate %s: %w", ref, err)
		}
		return nil
	}
	if _, err := s.NewActiveIn(sess.Project, sess.Name, cwd, nil); err != nil {
		return fmt.Errorf("recreate %s: %w", ref, err)
	}
	return nil
}

func (s *Service) recreateIdle(sess registry.Session, cwd string) error {
	name := sessionNameFor(sess)
	has, err := s.Tmux.HasSession(name)
	if err != nil {
		return err
	}
	env := s.publicEnv(sess.Project)
	if !has {
		if err := s.Tmux.NewSession(tmux.SessionOpts{
			Name: name, Window: sess.Name, Cwd: cwd, Env: env, RemainOnExit: sess.Kind == registry.KindShadow,
		}); err != nil {
			return err
		}
		s.decorateSession(name, sess.Project, cwd)
	} else if !windowExists(s.Tmux, name, sess.Name) {
		if err := s.Tmux.NewWindow(tmux.WindowOpts{
			Session: name, Name: sess.Name, Cwd: cwd, Env: env, RemainOnExit: sess.Kind == registry.KindShadow,
		}); err != nil {
			return err
		}
	}
	target, pid, err := s.paneInfo(name, sess.Name)
	if err != nil {
		return err
	}
	sess.Cwd = cwd
	sess.TmuxTarget = target
	sess.PanePID = pid
	registry.ApplyStatus(&sess, registry.StatusRunning, time.Now())
	sess.ExitCode = nil
	return s.DB.Update(sess)
}

func (s *Service) RemoveSession(ref string) error {
	sess, err := s.Lookup(ref)
	if err != nil {
		return err
	}
	if sess.TmuxTarget != "" {
		_ = s.Tmux.KillWindow(sess.TmuxTarget)
	}
	return s.DB.Delete(sess.ID)
}

func (s *Service) PruneStopped(now time.Time) ([]registry.Session, error) {
	return s.pruneStopped(now, false, true)
}

func (s *Service) PruneStoppedNow(dry bool) ([]registry.Session, error) {
	return s.pruneStopped(time.Now(), dry, false)
}

func (s *Service) pruneStopped(now time.Time, dry, useTTL bool) ([]registry.Session, error) {
	if s == nil || s.DB == nil {
		return nil, nil
	}
	var ttl time.Duration
	if useTTL {
		if s.Cfg == nil {
			ttl = 24 * time.Hour
		} else {
			ttl = s.Cfg.StoppedTTLDuration()
		}
		if ttl <= 0 {
			return nil, nil
		}
	}
	rows, err := s.DB.List(true)
	if err != nil {
		return nil, err
	}
	cutoff := now.Add(-ttl).Unix()
	var out []registry.Session
	for _, r := range rows {
		if r.Status != registry.StatusStopped && r.Status != registry.StatusExited {
			continue
		}
		if useTTL {
			if r.StoppedAt == nil || *r.StoppedAt > cutoff {
				continue
			}
		}
		if !dry {
			ref := r.Project + "/" + r.Name
			if err := s.RemoveSession(ref); err != nil {
				return out, err
			}
			ago := now.Sub(time.Unix(0, 0))
			if r.StoppedAt != nil {
				ago = now.Sub(time.Unix(*r.StoppedAt, 0))
			}
			log.Printf("devhub: pruned stopped session %s (stopped %s ago)", ref, FormatStoppedAge(ago))
		}
		out = append(out, r)
	}
	return out, nil
}

func FormatStoppedAge(d time.Duration) string {
	if d < 0 {
		d = -d
	}
	if d < time.Hour {
		m := int(d.Minutes())
		if m < 1 {
			m = 1
		}
		return fmt.Sprintf("%dm", m)
	}
	return fmt.Sprintf("%dh", int(d.Hours()))
}

func (s *Service) Kill(ref string) error {
	sess, err := s.Lookup(ref)
	if err != nil {
		return err
	}
	st := registry.StatusExited
	if sess.Kind == registry.KindShadow {
		st = registry.StatusStopped
	}
	return s.killWith(ref, st)
}

func (s *Service) Stop(ref string) error {
	return s.killWith(ref, registry.StatusStopped)
}

func (s *Service) killWith(ref string, st registry.Status) error {
	sess, err := s.Lookup(ref)
	if err != nil {
		return err
	}
	if s.Remote != nil && sess.ID != 0 && st == registry.StatusExited {
		return s.Remote.Delete(sess.ID)
	}
	if sess.TmuxTarget != "" {
		_ = s.Tmux.KillWindow(sess.TmuxTarget)
	}
	registry.ApplyStatus(&sess, st, time.Now())
	sess.PanePID = 0
	err = s.DB.Update(sess)
	res := "ok"
	if err != nil {
		res = err.Error()
	}
	s.Audit(Caller(), "kill", ref, res)
	return err
}

func (s *Service) Restart(ref string) error {
	sess, err := s.Lookup(ref)
	if err != nil {
		return err
	}
	if s.Remote != nil && sess.ID != 0 {
		return s.Remote.Restart(sess.ID)
	}
	cmd := ParseArgv(sess)
	if len(cmd) == 0 {
		return fmt.Errorf("%s has no stored command to restart", ref)
	}
	cwd := sess.Cwd
	if p, err := s.Cfg.ProjectPath(sess.Project); err == nil {
		cwd = p
	}
	if cwd == "" {
		return fmt.Errorf("no cwd for %s", ref)
	}
	extra := map[string]string{}
	if s.ProfileEnv != nil {
		if m := s.ProfileEnv(sess.Project); m != nil {
			extra = m
		}
	}
	env := s.publicEnv(sess.Project)
	_ = extra
	cmd = s.wrapCommand(sess.ID, cmd)
	var sessionName string
	remain := false
	if sess.Kind == registry.KindShadow {
		sessionName = tmux.ShadowSession(sess.Project)
		remain = true
	} else {
		sessionName = tmux.ProjectSession(sess.Project)
	}
	if sess.TmuxTarget != "" {
		if ok, _ := s.Tmux.HasPane(sess.TmuxTarget); ok {
			if err := s.Tmux.RespawnPane(tmux.RespawnOpts{
				Target: sess.TmuxTarget, Cwd: cwd, Command: cmd, Env: env,
			}); err != nil {
				return err
			}
			target, pid, err := s.paneInfo(sessionName, sess.Name)
			if err != nil {
				return err
			}
			sess.TmuxTarget = target
			sess.PanePID = pid
			registry.ApplyStatus(&sess, registry.StatusRunning, time.Now())
			sess.ExitCode = nil
			sess.CreatedAt = time.Now()
			sess.RestartCount++
			err = s.DB.Update(sess)
			res := "ok"
			if err != nil {
				res = err.Error()
			}
			s.Audit(Caller(), "restart", ref, res)
			return err
		}
	}
	has, err := s.Tmux.HasSession(sessionName)
	if err != nil {
		return err
	}
	if !has {
		if err := s.Tmux.NewSession(tmux.SessionOpts{
			Name: sessionName, Window: sess.Name, Cwd: cwd, Command: cmd, Env: env, RemainOnExit: remain,
		}); err != nil {
			return err
		}
		s.decorateSession(sessionName, sess.Project, cwd)
	} else {
		if err := s.Tmux.NewWindow(tmux.WindowOpts{
			Session: sessionName, Name: sess.Name, Cwd: cwd, Command: cmd, Env: env, RemainOnExit: remain,
		}); err != nil {
			return err
		}
	}
	target, pid, err := s.paneInfo(sessionName, sess.Name)
	if err != nil {
		return err
	}
	sess.TmuxTarget = target
	sess.PanePID = pid
	registry.ApplyStatus(&sess, registry.StatusRunning, time.Now())
	sess.ExitCode = nil
	sess.CreatedAt = time.Now()
	sess.RestartCount++
	err = s.DB.Update(sess)
	res := "ok"
	if err != nil {
		res = err.Error()
	}
	s.Audit(Caller(), "restart", ref, res)
	return err
}

func (s *Service) Promote(ref string) error {
	sess, err := s.Lookup(ref)
	if err != nil {
		return err
	}
	if sess.Kind != registry.KindShadow {
		return fmt.Errorf("%s is not a shadow terminal", ref)
	}
	cwd, err := s.Cfg.ProjectPath(sess.Project)
	if err != nil {
		return err
	}
	if _, err := s.ensureProjectSession(sess.Project, cwd, "", nil); err != nil {
		return err
	}
	dst := tmux.ProjectSession(sess.Project)
	if err := s.Tmux.MoveWindow(sess.TmuxTarget, dst); err != nil {
		return err
	}
	sess.Kind = registry.KindActive
	if target, pid, err := s.paneInfo(dst, sess.Name); err == nil {
		sess.TmuxTarget = target
		sess.PanePID = pid
	}
	return s.DB.Update(sess)
}

func (s *Service) Rename(ref, newName string) error {
	newName = strings.TrimSpace(newName)
	if newName == "" {
		return fmt.Errorf("new name is required")
	}
	sess, err := s.Lookup(ref)
	if err != nil {
		return err
	}
	if sess.TmuxTarget != "" {
		if err := s.Tmux.RenameWindow(sess.TmuxTarget, newName); err != nil {
			return err
		}
	}
	sess.Name = newName
	return s.DB.Update(sess)
}

func (s *Service) Jump(n int, session string) error {
	if n < 1 || n > 9 {
		return fmt.Errorf("jump target must be 1-9")
	}
	if session == "" {
		var err error
		session, err = s.Tmux.CurrentSession()
		if err != nil {
			return err
		}
	}
	project, ok := tmux.ProjectFromSession(session)
	if !ok {
		return fmt.Errorf("not in a project session")
	}
	name := fmt.Sprintf("v%d", n)
	return s.Attach(project + "/" + name)
}

func (s *Service) SwitchProject(name string) error {
	if _, err := s.Cfg.ProjectPath(name); err != nil {
		return err
	}
	row, err := s.NewActive(name, "v1")
	if err != nil {
		return err
	}
	_ = s.EnsureMonitor()
	target := row.TmuxTarget
	if target == "" {
		target = tmux.ProjectSession(name)
	}
	base, window := splitTmuxTarget(target, tmux.ProjectSession(name), "")
	return s.SwitchTo(base, window, "")
}

func (s *Service) EnsureMain() error {
	if err := s.Tmux.EnsureServer(); err != nil {
		return err
	}
	has, err := s.Tmux.HasSession(tmux.MainSession)
	if err != nil {
		return err
	}
	if !has {
		home, _ := os.UserHomeDir()
		if home == "" {
			home = "."
		}
		if err := s.Tmux.NewSession(tmux.SessionOpts{Name: tmux.MainSession, Window: tmux.MainWindow, Cwd: home}); err != nil {
			return err
		}
	}
	if err := s.ApplyTmuxConf(); err != nil {
		return err
	}
	if err := s.EnsureMonitor(); err != nil {
		return err
	}
	if os.Getenv("DEVHUB_DETACH") == "1" {
		return nil
	}
	return s.EnsureMainTab("")
}

func (s *Service) ApplyKeybindings() error {
	return s.ApplyTmuxConf()
}

func (s *Service) ApplyKeybindingsForce(force bool) error {
	return s.ApplyTmuxConf()
}

func TmuxConfHash(body string) string {
	sum := sha256.Sum256([]byte(body))
	return hex.EncodeToString(sum[:])
}

func (s *Service) KeybindingsStale() bool {
	path := s.Cfg.TmuxConfPath()
	body := RenderTmuxConf(s.Cfg, s.Executable())
	want := TmuxConfHash(body)
	got, err := os.ReadFile(path + ".hash")
	if err != nil {
		return true
	}
	return strings.TrimSpace(string(got)) != want
}

// ApplyTmuxConf regenerates ~/.devhub/tmux.conf and sources it into the
// -L devhub server. It is idempotent: a second call writes the same bytes
// and sources again. No running server is not an error after the file is written.
func (s *Service) ApplyTmuxConf() error {
	if s.Cfg == nil {
		return fmt.Errorf("config is not set")
	}
	path := s.Cfg.TmuxConfPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	body := RenderTmuxConf(s.Cfg, s.Executable())
	hash := TmuxConfHash(body)
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(path+".hash", []byte(hash+"\n"), 0o644); err != nil {
		return err
	}
	if s.Tmux == nil {
		return nil
	}
	err := s.Tmux.SourceFile(path)
	if errors.Is(err, tmux.ErrNoServer) {
		return nil
	}
	return err
}

func MissingPrefixBindings(listKeys string) []string {
	var missing []string
	if !prefixKeyBound(listKeys, "Space") {
		missing = append(missing, "prefix Space (panel)")
	}
	for _, p := range PopupBindings() {
		if !prefixKeyBound(listKeys, p.Key) {
			missing = append(missing, "prefix "+p.Key+" ("+p.UI+")")
		}
	}
	return missing
}

func prefixKeyBound(listKeys, key string) bool {
	for _, line := range strings.Split(listKeys, "\n") {
		if !strings.Contains(line, "-T prefix") {
			continue
		}
		fields := strings.Fields(line)
		for i := 0; i < len(fields)-1; i++ {
			if fields[i] == "prefix" && fields[i+1] == key {
				return true
			}
		}
	}
	return false
}

func CountBindKeys(conf string) int {
	n := 0
	for _, line := range strings.Split(conf, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "bind-key") {
			n++
		}
	}
	return n
}

func (s *Service) EnsureMonitor() error {
	if strings.HasSuffix(filepath.Base(s.Executable()), ".test") {
		return nil
	}
	lock, err := monitor.TryLock(s.Cfg.MonitorLockPath())
	if err != nil {
		// another monitor holds the lock
		return nil
	}
	_ = lock.Close() // release so the child can take it
	exe := s.Executable()
	cmd := exec.Command(exe, "daemon")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Stdout = nil
	cmd.Stderr = nil
	cmd.Stdin = nil
	return cmd.Start()
}

func (s *Service) paneInfo(session, window string) (target string, pid int, err error) {
	panes, err := s.Tmux.ListPanes()
	if err != nil {
		return "", 0, err
	}
	for _, p := range panes {
		if p.Session == session && p.Window == window {
			target = p.Target
			if p.WindowID != "" {
				target = p.Session + ":" + p.WindowID
			}
			return target, p.PID, nil
		}
	}
	return "", 0, fmt.Errorf("pane %s:%s not found", session, window)
}

func (s *Service) rollbackWindow(target string) {
	if target == "" {
		return
	}
	_ = s.Tmux.KillWindow(target)
}

var scriptNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

// ValidScriptName reports whether name can be a dev shortcut.
func ValidScriptName(name string) error {
	if !scriptNameRE.MatchString(name) {
		return fmt.Errorf("shortcut name must be letters, digits, _ or -")
	}
	return nil
}

// SaveScript stores a command to run later with dev <name>. An existing name is replaced.
func (s *Service) SaveScript(name, command, cwd string) error {
	if s == nil || s.Cfg == nil {
		return fmt.Errorf("config is not set")
	}
	name = strings.TrimSpace(name)
	if err := ValidScriptName(name); err != nil {
		return err
	}
	command = strings.TrimSpace(command)
	if command == "" {
		return fmt.Errorf("command is required")
	}
	if strings.ContainsAny(command, "\r\n") {
		return fmt.Errorf("command must be one line")
	}
	project, err := s.resolveProject("")
	if err != nil {
		return err
	}
	if strings.TrimSpace(cwd) == "" {
		cwd, err = s.Cfg.ProjectPath(project)
		if err != nil {
			return err
		}
	}
	if s.Cfg.Scripts == nil {
		s.Cfg.Scripts = map[string]config.Script{}
	}
	s.Cfg.Scripts[name] = config.Script{Command: command, Cwd: cwd, Project: project}
	return s.Cfg.Save()
}

// RunScript opens an active terminal named after the shortcut and types its command.
// A live window is attached and the command is not typed again.
func (s *Service) RunScript(name string) error {
	if s == nil || s.Cfg == nil {
		return fmt.Errorf("config is not set")
	}
	script, ok := s.Cfg.Scripts[name]
	if !ok || strings.TrimSpace(script.Command) == "" {
		return fmt.Errorf("no script %q", name)
	}
	if script.Project == "" {
		return fmt.Errorf("script %q has no project", name)
	}
	ref := script.Project + "/" + name
	existing, err := s.DB.GetByProjectName(script.Project, name)
	if err == nil {
		if existing.Kind != registry.KindActive {
			return fmt.Errorf("%s is not a terminal", ref)
		}
		if s.sessionLive(existing) {
			return s.Attach(ref)
		}
		if existing.Status == registry.StatusRunning {
			registry.ApplyStatus(&existing, registry.StatusStopped, time.Now())
			if err := s.DB.Update(existing); err != nil {
				return err
			}
		}
	}
	sess, err := s.NewActiveIn(script.Project, name, script.Cwd, nil)
	if err != nil {
		return err
	}
	if sess.TmuxTarget == "" {
		return fmt.Errorf("script %s has no pane", name)
	}
	if err := s.Tmux.SendLiteral(sess.TmuxTarget, script.Command); err != nil {
		return err
	}
	return s.Attach(ref)
}

func (s *Service) resolveProject(project string) (string, error) {
	if project != "" {
		if _, err := s.Cfg.ProjectPath(project); err != nil {
			return "", err
		}
		return project, nil
	}
	cur, err := s.Tmux.CurrentSession()
	if err == nil {
		if p, ok := tmux.ProjectFromSession(cur); ok {
			return p, nil
		}
	}
	if len(s.Cfg.Projects) == 1 {
		for name := range s.Cfg.Projects {
			return name, nil
		}
	}
	if len(s.Cfg.Projects) == 0 {
		return "", fmt.Errorf("no projects configured (devhub project add <name> <path>)")
	}
	return "", fmt.Errorf("specify --project (one of: %s)", strings.Join(projectNames(s.Cfg), ", "))
}

func projectNames(cfg *config.Config) []string {
	var names []string
	for n := range cfg.Projects {
		names = append(names, n)
	}
	return names
}

var nonName = regexp.MustCompile(`[^a-zA-Z0-9]+`)

func sanitizeName(cmd []string) string {
	base := strings.Join(cmd, "-")
	base = nonName.ReplaceAllString(base, "-")
	base = strings.Trim(base, "-")
	if len(base) > 32 {
		base = base[:32]
		base = strings.Trim(base, "-")
	}
	if base == "" {
		return "shadow"
	}
	return strings.ToLower(base)
}

func ParseJumpN(s string) (int, error) {
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, fmt.Errorf("invalid jump %q", s)
	}
	return n, nil
}

func Quote(s string) string {
	if s == "" {
		return "''"
	}
	return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'"
}

func PbcopyPath() string {
	if p, err := exec.LookPath("pbcopy"); err == nil {
		return p
	}
	return "/usr/bin/pbcopy"
}

// tmuxDefaultStatusFormat is the tmux 3.8 built-in status-format[0]: left,
// window list, right. Kept here so a blank row can sit above it.
const tmuxDefaultStatusFormat = "#[align=left range=left #{E:status-left-style}]#[push-default]#{T;=/#{status-left-length}:status-left}#[pop-default]#[norange default]#[list=on align=#{status-justify}]#[list=left-marker]<#[list=right-marker]>#[list=on]#{W:#[range=window|#{window_index} #{E:window-status-style}#{?#{&&:#{window_last_flag},#{!=:#{E:window-status-last-style},default}}, #{E:window-status-last-style},}#{?#{&&:#{window_bell_flag},#{!=:#{E:window-status-bell-style},default}}, #{E:window-status-bell-style},#{?#{&&:#{||:#{window_activity_flag},#{window_silence_flag}},#{!=:#{E:window-status-activity-style},default}}, #{E:window-status-activity-style},}}]#[push-default]#{T:window-status-format}#[pop-default]#[norange default]#{?loop_last_flag,,#{E:window-status-separator}},#[range=window|#{window_index} list=focus #{?#{!=:#{E:window-status-current-style},default},#{E:window-status-current-style},#{E:window-status-style}}#{?#{&&:#{window_last_flag},#{!=:#{E:window-status-last-style},default}}, #{E:window-status-last-style},}#{?#{&&:#{window_bell_flag},#{!=:#{E:window-status-bell-style},default}}, #{E:window-status-bell-style},#{?#{&&:#{||:#{window_activity_flag},#{window_silence_flag}},#{!=:#{E:window-status-activity-style},default}}, #{E:window-status-activity-style},}}]#[push-default]#{T:window-status-current-format}#[pop-default]#[norange list=on default]#{?loop_last_flag,,#{E:window-status-separator}}}#[nolist align=right range=right #{E:status-right-style}]#[push-default]#{T;=/#{status-right-length}:status-right}#[pop-default]#[norange default]"

func RenderTmuxConf(cfg *config.Config, exe string) string {
	prefix := config.DefaultPrefix
	if cfg != nil && cfg.Prefix != "" {
		prefix = cfg.Prefix
	}
	exeQ := Quote(exe)
	var b strings.Builder
	b.WriteString("# Generated by devhub. Do not edit.\n")
	b.WriteString("# Loaded via: tmux source-file ~/.devhub/tmux.conf\n\n")
	b.WriteString("unbind-key C-b\n")
	fmt.Fprintf(&b, "set-option -g prefix %s\n", prefix)
	fmt.Fprintf(&b, "bind-key %s send-prefix\n\n", prefix)
	b.WriteString("set-option -g default-terminal tmux-256color\n")
	b.WriteString("set-option -g status-interval 2\n")
	b.WriteString("set-option -g status-left-length 40\n")
	b.WriteString("set-option -g status-right-length 80\n")
	b.WriteString("set-option -g status-left '#[bold,fg=black,bg=#{@color}] #{@project} #[default] '\n")
	fmt.Fprintf(&b, "set-option -g status-right %s\n", Quote("#("+exeQ+" status --short)"))
	b.WriteString("set-option -g window-status-format '#[fg=black]#{@project}:#W#[default]'\n")
	b.WriteString("set-option -g window-status-current-format '#[bold,fg=black,bg=#{@color}] #{@project}:#W #[default]'\n")
	// One blank row between the shell and the status text. tmux draws
	// status-format[0] on the row closest to the pane, so the built-in
	// status line moves to status-format[1].
	b.WriteString("set-option -g status 2\n")
	b.WriteString("set-option -g status-format[0] '#[fill=default,bg=default]'\n")
	b.WriteString("set-option -g status-format[1] '" + tmuxDefaultStatusFormat + "'\n")
	b.WriteString("set-option -g mouse on\n")
	b.WriteString("set-option -g set-clipboard on\n")
	b.WriteString("set-option -g assume-paste-time 100\n")
	b.WriteString("if-shell -F '#{!=:#{mode-keys},vi}' 'set-option -gw mode-keys vi'\n")
	writeClipboardBinds(&b)
	b.WriteString("\n")

	b.WriteString("# Prefix bindings (Ctrl-Space fallback). Main entry is double-tap Right Command.\n")
	fmt.Fprintf(&b, "bind-key Space display-popup -E -w 90%% -h 80%% %s\n", Quote(exe+" panel"))
	b.WriteString("set-hook -gu client-session-changed\n")
	b.WriteString("set-hook -gu after-select-window\n")
	// run-shell executes only its first argument, so the whole shell command must be one quoted arg.
	touchHook := Quote("run-shell -b " + Quote(Quote(exe)+" touch"))
	fmt.Fprintf(&b, "set-hook -g client-session-changed %s\n", touchHook)
	fmt.Fprintf(&b, "set-hook -g after-select-window %s\n", touchHook)
	for _, p := range PopupBindings() {
		fmt.Fprintf(&b, "bind-key %s display-popup -E %s %s\n", p.Key, p.Size, Quote(exe+" "+p.UI))
	}
	b.WriteString("\n")
	for i := 1; i <= 9; i++ {
		cmd := Quote(exe + " jump " + strconv.Itoa(i))
		fmt.Fprintf(&b, "bind-key %d run-shell %s\n", i, cmd)
	}
	return b.String()
}

func writeClipboardBinds(b *strings.Builder) {
	pipe := Quote(PbcopyPath())
	copyCancel := "send-keys -X copy-pipe-and-cancel " + pipe
	for _, table := range []string{"copy-mode", "copy-mode-vi"} {
		fmt.Fprintf(b, "bind-key -T %s MouseDragEnd1Pane %s\n", table, copyCancel)
		fmt.Fprintf(b, "bind-key -T %s Enter %s\n", table, copyCancel)
		fmt.Fprintf(b, "bind-key -T %s DoubleClick1Pane select-pane \\; send-keys -X select-word \\; %s\n", table, copyCancel)
		fmt.Fprintf(b, "bind-key -T %s TripleClick1Pane select-pane \\; send-keys -X select-line \\; %s\n", table, copyCancel)
		fmt.Fprintf(b, "bind-key -T %s MouseDown1Pane select-pane \\; send-keys -X cancel\n", table)
	}
	fmt.Fprintf(b, "bind-key -T copy-mode-vi y %s\n", copyCancel)
	fmt.Fprintf(b, "bind-key -n DoubleClick1Pane select-pane \\; copy-mode -M \\; send-keys -X select-word \\; %s\n", copyCancel)
	fmt.Fprintf(b, "bind-key -n TripleClick1Pane select-pane \\; copy-mode -M \\; send-keys -X select-line \\; %s\n", copyCancel)
}

// PopupBinding is the TUI popup extension point (v4 palette can enumerate this list).
type PopupBinding struct {
	Key  string
	UI   string
	Size string
}

func PopupBindings() []PopupBinding {
	return []PopupBinding{
		{"s", "picker", "-w 80% -h 70%"},
		{"h", "shadows", "-w 80% -h 70%"},
		{"r", "top", "-w 90% -h 80%"},
		{"p", "projects", "-w 60% -h 50%"},
		{"P", "scan-ui", "-w 90% -h 80%"},
		{"k", "skills-ui", "-w 80% -h 70%"},
		{"o", "janitor", "-w 80% -h 70%"},
		{"u", "updown", "-w 50% -h 50%"},
		{"g", "gcp-ui", "-w 90% -h 80%"},
		{"e", "e2e-ui", "-w 80% -h 70%"},
		{"a", "alerts-ui", "-w 70% -h 60%"},
	}
}
