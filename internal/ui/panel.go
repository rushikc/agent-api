package ui

import (
	"fmt"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/rushikesh/devhub/internal/core"
	"github.com/rushikesh/devhub/internal/registry"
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

func RunPanel(svc *core.Service) error {
	m, err := newPanel(svc)
	if err != nil {
		return err
	}
	_, err = tea.NewProgram(m, tea.WithAltScreen()).Run()
	return err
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
	filter    string
	err       string
	confirm   string // "session:proj/name" or "project:name"
	width     int
	height    int
}

func newPanel(svc *core.Service) (panelModel, error) {
	m := panelModel{svc: svc, scan: openScanFromCache(svc)}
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
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i].Session, items[j].Session
		if a.Project != b.Project {
			return a.Project < b.Project
		}
		return a.Name < b.Name
	})
	m.sessions = items
	m.applyFilter()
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

func (m panelModel) Init() tea.Cmd { return nil }

func (m panelModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.child != nil {
		return m.updateChild(msg)
	}
	if m.tab == panelTabScan {
		return m.updateScan(msg)
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.scan.width, m.scan.height = msg.Width, msg.Height
		return m, nil
	case tea.KeyMsg:
		return m.updateList(msg)
	}
	return m, nil
}

func cmdWasQuit(cmd tea.Cmd) (tea.Cmd, bool) {
	if cmd == nil {
		return nil, false
	}
	msg := cmd()
	if _, ok := msg.(tea.QuitMsg); ok {
		return nil, true
	}
	return func() tea.Msg { return msg }, false
}

func (m panelModel) updateChild(msg tea.Msg) (tea.Model, tea.Cmd) {
	next, cmd := m.child.Update(msg)
	m.child = next
	fwd, quit := cmdWasQuit(cmd)
	if quit {
		m.child = nil
		return m, nil
	}
	return m, fwd
}

func (m *panelModel) switchTab(delta int) {
	n := len(panelTabNames)
	m.tab = (m.tab + delta%n + n) % n
	m.cursor = 0
	m.filter = ""
	m.applyFilter()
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
	fwd, quit := cmdWasQuit(cmd)
	if quit {
		return m, tea.Quit
	}
	return m, fwd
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
		case "esc", "n", "q":
			m.confirm = ""
			return m, nil
		case "enter", "y":
			return m.confirmDelete()
		}
		return m, nil
	}
	switch msg.String() {
	case "esc", "ctrl+c":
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
		return m, nil
	case "down", "j":
		if m.cursor < m.len()-1 {
			m.cursor++
		}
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
		}
	case "project":
		if err := m.svc.RemoveProject(rest, true); err != nil {
			m.err = err.Error()
			return m, nil
		}
		m.reloadProjects()
		_ = m.reloadSessions()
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
			u := updownModel{svc: m.svc}
			u.refresh()
			u.width = m.width
			m.child = u
		case "janitor":
			j := janitorModel{svc: m.svc}
			j.refresh()
			j.width = m.width
			m.child = j
		case "top":
			tp := newTop(m.svc)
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
		head := m.tabBar() + "\n"
		return head + m.scan.View()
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
		}
		for i, it := range m.sFiltered {
			kind := "active"
			if it.Session.Kind == registry.KindShadow {
				kind = "shadow"
			}
			idx := "-"
			if it.WindowIndex >= 0 {
				idx = fmt.Sprintf("%d", it.WindowIndex)
			}
			line := fmt.Sprintf("%s/%s  w%s  %s  %s", it.Session.Project, it.Session.Name, idx, kind, it.Session.Status)
			if m.pathMissing(it.Session.Project) {
				line += "  missing path"
			}
			if i == m.cursor {
				if m.pathMissing(it.Session.Project) {
					b.WriteString(selStyle.Render("> ") + dimStyle.Render(line) + "\n")
				} else {
					b.WriteString(selStyle.Render("> "+line) + "\n")
				}
			} else if m.pathMissing(it.Session.Project) {
				b.WriteString("  " + dimStyle.Render(line) + "\n")
			} else {
				b.WriteString("  " + rowStyle(it.Session.Kind, false).Render(line) + "\n")
			}
		}
	case panelTabProjects:
		if len(m.pFiltered) == 0 {
			b.WriteString(mutedStyle.Render("no projects") + "\n")
		}
		for i, n := range m.pFiltered {
			path := ""
			if m.svc.Cfg != nil {
				path = m.svc.Cfg.Projects[n]
			}
			count := m.runningCount(n)
			countTxt := fmt.Sprintf("(%d)", count)
			prefix := n + " "
			rest := "  " + path
			missing := m.pathMissing(n)
			if missing {
				rest += "  missing path"
			}
			cur := "  "
			if i == m.cursor {
				cur = selStyle.Render("> ")
			}
			name := n
			if i == m.cursor && !missing {
				name = selStyle.Render(n)
			}
			if missing {
				b.WriteString(cur + dimStyle.Render(prefix+countTxt+rest) + "\n")
			} else if count == 0 {
				b.WriteString(cur + name + " " + dimStyle.Render(countTxt) + rest + "\n")
			} else {
				b.WriteString(cur + name + " " + countTxt + rest + "\n")
			}
		}
	case panelTabActions:
		for i, a := range panelActions {
			if i == m.cursor {
				b.WriteString(selStyle.Render("> "+a.Name) + "\n")
			} else {
				b.WriteString("  " + a.Name + "\n")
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
	return b.String()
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
