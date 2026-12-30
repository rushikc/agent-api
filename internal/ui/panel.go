package ui

import (
	"fmt"
	"os"
	"os/signal"
	"sort"
	"strings"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/rushikesh/devhub/internal/config"
	"github.com/rushikesh/devhub/internal/core"
	"github.com/rushikesh/devhub/internal/janitor"
	"github.com/rushikesh/devhub/internal/monitor"
	"github.com/rushikesh/devhub/internal/registry"
	"github.com/rushikesh/devhub/internal/tmux"
)

const (
	panelTabSessions = iota
	panelTabProjects
	panelTabScan
	panelTabActions
)

var panelTabNames = []string{"sessions", "projects", "scan", "actions"}

type panelAction struct {
	ID   string
	Name string
}

var panelActions = []panelAction{
	{ID: "updown", Name: "Up / down profile"},
	{ID: "janitor", Name: "Janitor (ports / orphans)"},
	{ID: "top", Name: "RAM / CPU"},
}

type backMsg struct{}

const backDebounce = 300 * time.Millisecond

func ResolvePanelContext(tm tmux.Client, from, client string) (string, string) {
	needFrom := from == ""
	needClient := client == ""
	if (needFrom || needClient) && os.Getenv("TMUX") != "" && tm != nil {
		sess, win, name, err := tm.ClientContext()
		if err == nil {
			if needFrom && sess != "" && win != "" {
				from = sess + ":" + win
			}
			if needClient && name != "" {
				client = name
			}
		}
	}
	if client == "" {
		client = tmux.TTYName()
	}
	if from != "" {
		from = tmux.NormalizeTarget(from)
	}
	return from, client
}

func RunPanel(svc *core.Service, from, client string) error {
	var tm tmux.Client
	if svc != nil {
		tm = svc.Tmux
	}
	from, client = ResolvePanelContext(tm, from, client)
	if svc != nil {
		svc.Client = client
	}
	m, err := newPanel(svc, from)
	if err != nil {
		return err
	}
	pidPath := ""
	if client != "" && svc != nil && svc.Cfg != nil {
		pidPath = config.PanelPIDPath(svc.Cfg.Dir(), client)
		_ = config.WritePanelPID(pidPath, os.Getpid())
		defer func() { _ = config.RemovePanelPID(pidPath) }()
	}
	p := tea.NewProgram(m, tea.WithAltScreen())
	usr1 := make(chan os.Signal, 1)
	signal.Notify(usr1, syscall.SIGUSR1)
	defer signal.Stop(usr1)
	intc := make(chan os.Signal, 1)
	signal.Notify(intc, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(intc)
	go func() {
		for range usr1 {
			p.Send(backMsg{})
		}
	}()
	go func() {
		_, ok := <-intc
		if !ok {
			return
		}
		_ = config.RemovePanelPID(pidPath)
		p.Quit()
	}()
	_, err = p.Run()
	return err
}

type panelPortsMsg struct {
	ports  []janitor.Port
	claude map[string]int
}

type panelModel struct {
	svc       *core.Service
	tab       int
	sessions  []core.SessionView
	sFiltered []core.SessionView
	projects  []string
	pFiltered []string
	scan      scanModel
	child     tea.Model
	cursor    int
	offset    int
	filter    string
	err       string
	confirm   string // "session:proj/name" or "project:name"
	width     int
	height    int
	ports     map[string][]int
	claude    map[string]int
	from      string
	startedAt time.Time
}

func newPanel(svc *core.Service, from string) (panelModel, error) {
	m := panelModel{svc: svc, scan: openScanFromCache(svc), from: from, startedAt: time.Now()}
	m.scan.chrome = 1
	if err := m.reloadSessions(); err != nil {
		return panelModel{}, err
	}
	m.reloadProjects()
	return m, nil
}

func (m *panelModel) reloadSessions() error {
	items, err := m.svc.List(true)
	if err != nil {
		return err
	}
	core.SortSessions(items, m.from)
	m.sessions = items
	m.applyFilter()
	m.cursor = 0
	return nil
}

func (m panelModel) runningCount(project string) int {
	n := 0
	for _, it := range m.sessions {
		if it.Session.Project == project && it.Session.Status == registry.StatusRunning {
			n++
		}
	}
	return n
}

func (m *panelModel) reloadProjects() {
	names := make([]string, 0, len(m.svc.Cfg.Projects))
	for n := range m.svc.Cfg.Projects {
		names = append(names, n)
	}
	sort.Strings(names)
	m.projects = names
	m.applyFilter()
}

func (m *panelModel) applyFilter() {
	m.sFiltered = nil
	for _, it := range m.sessions {
		if fuzzyMatch(m.filter, sessionHaystack(it)) {
			m.sFiltered = append(m.sFiltered, it)
		}
	}
	m.pFiltered = nil
	for _, n := range m.projects {
		hay := n
		if m.svc.Cfg != nil {
			hay += " " + m.svc.Cfg.Projects[n]
		}
		if fuzzyMatch(m.filter, hay) {
			m.pFiltered = append(m.pFiltered, n)
		}
	}
	n := m.len()
	if m.cursor >= n {
		m.cursor = n - 1
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
	m.offset = 0
}

func (m panelModel) len() int {
	switch m.tab {
	case panelTabSessions:
		return len(m.sFiltered)
	case panelTabProjects:
		return len(m.pFiltered)
	case panelTabActions:
		return len(panelActions)
	default:
		return 0
	}
}

func (m panelModel) Init() tea.Cmd { return m.portsCmd() }

func (m panelModel) listWidth() int {
	if m.width > 0 {
		return m.width
	}
	return 80
}

func (m panelModel) portsCmd() tea.Cmd {
	svc := m.svc
	return func() tea.Msg {
		if svc == nil || svc.DB == nil {
			return panelPortsMsg{}
		}
		rows, err := svc.DB.List(true)
		if err != nil {
			return panelPortsMsg{}
		}
		ports, err := janitor.ListPorts(rows, nil)
		if err != nil {
			return panelPortsMsg{}
		}
		return panelPortsMsg{ports: ports, claude: claudeBySession(rows)}
	}
}

func claudeBySession(rows []registry.Session) map[string]int {
	var roots []int32
	for _, r := range rows {
		if r.Status == registry.StatusRunning && r.PanePID > 0 {
			roots = append(roots, int32(r.PanePID))
		}
	}
	if len(roots) == 0 {
		return nil
	}
	counts := monitor.ClaudeCounts(monitor.ReadPS(), roots)
	out := map[string]int{}
	for _, r := range rows {
		if n := counts[int32(r.PanePID)]; n > 0 {
			out[r.Project+"/"+r.Name] = n
		}
	}
	return out
}

func (m *panelModel) applyPorts(ports []janitor.Port) {
	next := map[string][]int{}
	for _, p := range ports {
		if p.Project == "" || p.Name == "" {
			continue
		}
		key := p.Project + "/" + p.Name
		next[key] = append(next[key], p.Port)
	}
	m.ports = next
}

func (m panelModel) sessionPorts(project, name string) []int {
	if m.ports == nil {
		return nil
	}
	return m.ports[project+"/"+name]
}

func (m panelModel) projectHasPorts(project string) bool {
	for _, it := range m.sessions {
		if it.Session.Project != project {
			continue
		}
		if len(m.sessionPorts(it.Session.Project, it.Session.Name)) > 0 {
			return true
		}
	}
	return false
}

func (m panelModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if sz, ok := msg.(tea.WindowSizeMsg); ok {
		m.width, m.height = sz.Width, sz.Height
		m.scan.width, m.scan.height = sz.Width, sz.Height
		m.scan.chrome = 1
		m.syncOffset()
		if m.child != nil {
			return m.updateChild(msg)
		}
		if m.tab == panelTabScan {
			return m.updateScan(msg)
		}
		return m, nil
	}
	if _, ok := msg.(backMsg); ok {
		if !m.startedAt.IsZero() && time.Since(m.startedAt) < backDebounce {
			return m, nil
		}
		return m.goBack()
	}
	if _, ok := msg.(childDoneMsg); ok {
		m.child = nil
		return m, nil
	}
	if ports, ok := msg.(panelPortsMsg); ok {
		m.applyPorts(ports.ports)
		m.claude = ports.claude
		return m, nil
	}
	if k, ok := msg.(tea.KeyMsg); ok && k.String() == "esc" {
		return m.goBack()
	}
	if m.child != nil {
		return m.updateChild(msg)
	}
	if m.tab == panelTabScan {
		return m.updateScan(msg)
	}
	switch msg := msg.(type) {
	case tea.KeyMsg:
		next, cmd := m.updateList(msg)
		if p, ok := next.(panelModel); ok {
			p.syncOffset()
			return p, cmd
		}
		return next, cmd
	}
	return m, nil
}

func (m panelModel) goBack() (tea.Model, tea.Cmd) {
	if m.child != nil {
		return m.updateChild(tea.KeyMsg{Type: tea.KeyEsc})
	}
	if m.confirm != "" {
		m.confirm = ""
		return m, nil
	}
	if m.tab == panelTabScan {
		return m.updateScan(tea.KeyMsg{Type: tea.KeyEsc})
	}
	return m, tea.Quit
}

func (m panelModel) updateChild(msg tea.Msg) (tea.Model, tea.Cmd) {
	next, cmd := m.child.Update(msg)
	m.child = next
	return m, cmd
}

func (m *panelModel) switchTab(delta int) {
	n := len(panelTabNames)
	m.tab = (m.tab + delta%n + n) % n
	m.cursor = 0
	m.offset = 0
	m.filter = ""
	m.applyFilter()
}

func (m *panelModel) syncOffset() {
	rows := m.listRows()
	n := m.len()
	if rows < 1 {
		rows = 1
	}
	if m.cursor < m.offset {
		m.offset = m.cursor
	}
	if m.cursor >= m.offset+rows {
		m.offset = m.cursor - rows + 1
	}
	maxOff := n - rows
	if maxOff < 0 {
		maxOff = 0
	}
	if m.offset > maxOff {
		m.offset = maxOff
	}
	if m.offset < 0 {
		m.offset = 0
	}
}

func (m panelModel) listRows() int {
	if m.height <= 0 {
		n := m.len()
		if n < 1 {
			return 1
		}
		return n
	}
	avail := m.height - 1 // tab bar
	if m.confirm != "" {
		avail--
	}
	if m.filter != "" {
		avail -= 2
	}
	if m.err != "" {
		avail--
	}
	avail-- // help
	if avail < 1 {
		return 1
	}
	return avail
}

func (m panelModel) scanStealsArrows() bool {
	switch m.scan.mode {
	case scanEdit, scanConfirm, scanKill, scanBusy, scanToast:
		return true
	default:
		return false
	}
}

func (m panelModel) updateScan(msg tea.Msg) (tea.Model, tea.Cmd) {
	if k, ok := msg.(tea.KeyMsg); ok {
		switch k.String() {
		case "tab":
			m.switchTab(1)
			return m, nil
		case "shift+tab":
			m.switchTab(-1)
			return m, nil
		case "right":
			if !m.scanStealsArrows() {
				m.switchTab(1)
				return m, nil
			}
		case "left":
			if !m.scanStealsArrows() {
				m.switchTab(-1)
				return m, nil
			}
		case "l":
			if !m.scanStealsArrows() && m.scan.filter == "" {
				m.switchTab(1)
				return m, nil
			}
		case "h":
			if !m.scanStealsArrows() && m.scan.filter == "" {
				m.switchTab(-1)
				return m, nil
			}
		}
	}
	next, cmd := m.scan.Update(msg)
	if sm, ok := next.(scanModel); ok {
		m.scan = sm
	}
	return m, cmd
}

func (m panelModel) pathMissing(project string) bool {
	if m.svc == nil || m.svc.Cfg == nil {
		return true
	}
	_, err := m.svc.Cfg.ProjectPath(project)
	return err != nil
}

func (m panelModel) updateList(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.confirm != "" {
		switch msg.String() {
		case "n", "q":
			m.confirm = ""
			return m, nil
		case "enter", "y":
			return m.confirmDelete()
		}
		return m, nil
	}
	switch msg.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "q":
		if m.filter == "" {
			return m, tea.Quit
		}
	case "tab", "right":
		m.switchTab(1)
		return m, nil
	case "shift+tab", "left":
		m.switchTab(-1)
		return m, nil
	case "h":
		if m.filter != "" {
			m.filter += "h"
			m.cursor = 0
			m.applyFilter()
			return m, nil
		}
		m.switchTab(-1)
		return m, nil
	case "l":
		if m.filter != "" {
			m.filter += "l"
			m.cursor = 0
			m.applyFilter()
			return m, nil
		}
		m.switchTab(1)
		return m, nil
	case "up", "k":
		if m.cursor > 0 {
			m.cursor--
		}
		m.syncOffset()
		return m, nil
	case "down", "j":
		if m.cursor < m.len()-1 {
			m.cursor++
		}
		m.syncOffset()
		return m, nil
	case "enter":
		return m.act()
	case "d":
		return m.askDelete()
	case "x":
		if m.tab == panelTabProjects {
			return m.askDelete()
		}
	case "backspace":
		if m.filter != "" {
			m.filter = m.filter[:len(m.filter)-1]
			m.cursor = 0
			m.applyFilter()
		}
		return m, nil
	}
	if len(msg.Runes) == 1 && msg.Type == tea.KeyRunes {
		m.filter += string(msg.Runes)
		m.cursor = 0
		m.applyFilter()
	}
	return m, nil
}

func (m panelModel) askDelete() (tea.Model, tea.Cmd) {
	switch m.tab {
	case panelTabSessions:
		if m.cursor < 0 || m.cursor >= len(m.sFiltered) {
			return m, nil
		}
		it := m.sFiltered[m.cursor]
		m.confirm = "session:" + it.Session.Project + "/" + it.Session.Name
	case panelTabProjects:
		if m.cursor < 0 || m.cursor >= len(m.pFiltered) {
			return m, nil
		}
		name := m.pFiltered[m.cursor]
		m.confirm = "project:" + name
	}
	return m, nil
}

func (m panelModel) confirmDelete() (tea.Model, tea.Cmd) {
	c := m.confirm
	m.confirm = ""
	kind, rest, _ := strings.Cut(c, ":")
	switch kind {
	case "session":
		if err := m.svc.RemoveSession(rest); err != nil {
			m.err = err.Error()
			return m, nil
		}
		if err := m.reloadSessions(); err != nil {
			m.err = err.Error()
			return m, nil
		}
		return m, m.portsCmd()
	case "project":
		if err := m.svc.RemoveProject(rest, true); err != nil {
			m.err = err.Error()
			return m, nil
		}
		m.reloadProjects()
		if err := m.reloadSessions(); err != nil {
			m.err = err.Error()
			return m, nil
		}
		return m, m.portsCmd()
	}
	return m, nil
}

func (m panelModel) act() (tea.Model, tea.Cmd) {
	switch m.tab {
	case panelTabSessions:
		if m.cursor < 0 || m.cursor >= len(m.sFiltered) {
			return m, nil
		}
		it := m.sFiltered[m.cursor]
		ref := it.Session.Project + "/" + it.Session.Name
		if m.pathMissing(it.Session.Project) {
			m.err = "project path missing; press d to delete this session"
			return m, nil
		}
		if err := m.svc.Attach(ref); err != nil {
			m.err = err.Error()
			return m, nil
		}
		return m, tea.Quit
	case panelTabProjects:
		if m.cursor < 0 || m.cursor >= len(m.pFiltered) {
			return m, nil
		}
		name := m.pFiltered[m.cursor]
		if m.pathMissing(name) {
			m.err = "project path missing; press d to remove this project"
			return m, nil
		}
		sess, err := m.svc.NewActive(name, "")
		if err != nil {
			m.err = err.Error()
			return m, nil
		}
		ref := sess.Project + "/" + sess.Name
		if err := m.svc.Attach(ref); err != nil {
			m.err = err.Error()
			return m, nil
		}
		return m, tea.Quit
	case panelTabActions:
		if m.cursor < 0 || m.cursor >= len(panelActions) {
			return m, nil
		}
		switch panelActions[m.cursor].ID {
		case "updown":
			u := updownModel{svc: m.svc, embedded: true, width: m.width}
			u.refresh()
			m.child = u
		case "janitor":
			j := janitorModel{svc: m.svc, embedded: true, width: m.width}
			j.refresh()
			m.child = j
		case "top":
			tp := newTop(m.svc, true)
			tp.width, tp.height = m.width, m.height
			m.child = tp
			return m, tp.Init()
		}
	}
	return m, nil
}

func (m panelModel) View() string {
	if m.child != nil {
		return m.child.View()
	}
	if m.tab == panelTabScan {
		m.scan.chrome = 1
		m.scan.width, m.scan.height = m.width, m.height
		head := m.tabBar() + "\n"
		return clampTop(head+m.scan.View(), m.height)
	}
	var b strings.Builder
	b.WriteString(m.tabBar() + "\n")
	if m.confirm != "" {
		b.WriteString(errStyle.Render("delete "+m.confirm+"? [enter/y] [esc]") + "\n")
	}
	switch m.tab {
	case panelTabSessions:
		if len(m.sFiltered) == 0 {
			b.WriteString(mutedStyle.Render("no sessions") + "\n")
			break
		}
		raw := make([][]string, 0, len(m.sFiltered))
		start, end := m.windowBounds(len(m.sFiltered))
		for i, it := range m.sFiltered {
			if i < start || i >= end {
				continue
			}
			kind := "active"
			if it.Session.Kind == registry.KindShadow {
				kind = "shadow"
			}
			cur := " "
			if i == m.cursor {
				cur = ">"
			}
			here := ""
			if registry.MatchTmuxTarget(it.Session, m.from) {
				here = "●"
			}
			name := it.Session.Project + "/" + it.Session.Name
			if m.pathMissing(it.Session.Project) {
				name += "  missing path"
			}
			status := string(it.Session.Status)
			if it.Session.Status != registry.StatusRunning && it.Session.StoppedAt != nil {
				status = status + " " + core.FormatStoppedAge(time.Since(time.Unix(*it.Session.StoppedAt, 0)))
			}
			raw = append(raw, []string{
				cur,
				here,
				name,
				kind,
				status,
				monitor.FormatSessionBadge(m.claude[it.Session.Project+"/"+it.Session.Name], m.sessionPorts(it.Session.Project, it.Session.Name)),
			})
		}
		aligned := alignRows(raw, m.listWidth(), shrinkCol{Col: 2, Min: 10})
		for i, cells := range aligned {
			it := m.sFiltered[start+i]
			missing := m.pathMissing(it.Session.Project)
			stopped := it.Session.Status != registry.StatusRunning
			sel := start+i == m.cursor
			st := rowStyle(it.Session.Kind, sel)
			if missing || stopped {
				st = dimStyle
			} else if sel {
				st = selStyle
			}
			cur := cells[0]
			if sel {
				cur = selStyle.Render(cur)
			}
			here := cells[1]
			if strings.TrimSpace(here) != "" {
				here = selStyle.Render(here)
			}
			name, kind, status, ports := st.Render(cells[2]), st.Render(cells[3]), st.Render(cells[4]), cells[5]
			if strings.TrimSpace(cells[5]) != "" && !stopped {
				ports = selStyle.Render(cells[5])
			} else {
				ports = st.Render(cells[5])
			}
			b.WriteString(fitLine([]string{cur, here, name, kind, status, ports}, m.listWidth()) + "\n")
		}
	case panelTabProjects:
		if len(m.pFiltered) == 0 {
			b.WriteString(mutedStyle.Render("no projects") + "\n")
			break
		}
		raw := make([][]string, 0, len(m.pFiltered))
		start, end := m.windowBounds(len(m.pFiltered))
		for i, n := range m.pFiltered {
			if i < start || i >= end {
				continue
			}
			path := ""
			if m.svc.Cfg != nil {
				path = m.svc.Cfg.Projects[n]
			}
			if m.pathMissing(n) {
				path += "  missing path"
			}
			count := m.runningCount(n)
			dot := ""
			if m.projectHasPorts(n) {
				dot = "●"
			}
			cur := " "
			if i == m.cursor {
				cur = ">"
			}
			raw = append(raw, []string{cur, n, fmt.Sprintf("(%d)", count), dot, path})
		}
		aligned := alignRows(raw, m.listWidth(), shrinkCol{Col: 4, Min: 0}, shrinkCol{Col: 1, Min: 10})
		for i, cells := range aligned {
			n := m.pFiltered[start+i]
			missing := m.pathMissing(n)
			sel := start+i == m.cursor
			cur := cells[0]
			if sel {
				cur = selStyle.Render(cur)
			}
			name, count, dot, path := cells[1], cells[2], cells[3], cells[4]
			if missing {
				b.WriteString(fitLine([]string{cur, dimStyle.Render(name), dimStyle.Render(count), dimStyle.Render(dot), dimStyle.Render(path)}, m.listWidth()) + "\n")
				continue
			}
			if sel {
				name = selStyle.Render(name)
			}
			if m.runningCount(n) == 0 {
				count = dimStyle.Render(count)
			}
			if strings.TrimSpace(cells[3]) != "" {
				dot = selStyle.Render(cells[3])
			}
			b.WriteString(fitLine([]string{cur, name, count, dot, path}, m.listWidth()) + "\n")
		}
	case panelTabActions:
		raw := make([][]string, 0, len(panelActions))
		start, end := m.windowBounds(len(panelActions))
		for i, a := range panelActions {
			if i < start || i >= end {
				continue
			}
			cur := " "
			if i == m.cursor {
				cur = ">"
			}
			raw = append(raw, []string{cur, a.Name})
		}
		aligned := alignRows(raw, m.listWidth(), shrinkCol{Col: 1, Min: 1})
		for i, cells := range aligned {
			cur, name := cells[0], cells[1]
			line := fitLine([]string{cur, name}, m.listWidth())
			if start+i == m.cursor {
				b.WriteString(selStyle.Render(line) + "\n")
			} else {
				b.WriteString(line + "\n")
			}
		}
	}
	if m.filter != "" {
		b.WriteString("\n" + mutedStyle.Render("/"+m.filter) + "\n")
	}
	if m.err != "" {
		b.WriteString(renderError(m.err) + "\n")
	}
	b.WriteString(renderHelp([]string{"←/→ or tab switch", "↑/↓ move", "enter open/new", "d delete", "esc"}, m.width))
	return clampTop(b.String(), m.height)
}

func (m panelModel) windowBounds(n int) (int, int) {
	if m.height <= 0 {
		return 0, n
	}
	start := m.offset
	end := start + m.listRows()
	if end > n {
		end = n
	}
	if start > end {
		start = end
	}
	return start, end
}

func (m panelModel) tabBar() string {
	var parts []string
	for i, name := range panelTabNames {
		if i == m.tab {
			parts = append(parts, selStyle.Render("["+name+"]"))
		} else {
			parts = append(parts, mutedStyle.Render(name))
		}
	}
	return renderHeader("devhub", strings.Join(parts, "  "), m.width)
}
