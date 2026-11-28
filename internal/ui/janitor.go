package ui

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/rushikesh/devhub/internal/core"
	"github.com/rushikesh/devhub/internal/janitor"
	"github.com/rushikesh/devhub/internal/tmux"
)

func RunJanitor(svc *core.Service) error {
	m := janitorModel{svc: svc, tab: 0}
	m.refresh()
	_, err := tea.NewProgram(m, tea.WithAltScreen()).Run()
	return err
}

type janitorModel struct {
	svc       *core.Service
	tab       int
	ports     []janitor.Port
	orphans   []janitor.Orphan
	idle      []janitor.IdleSession
	cursor    int
	confirm   bool
	detail    string
	err       string
	width     int
	filtering bool
	filter    string
	embedded  bool
}

var janitorTabNames = []string{"ports", "orphans", "idle"}

func (m *janitorModel) refresh() {
	rows, _ := m.svc.DB.List(false)
	m.ports, _ = janitor.ListPorts(rows, nil)
	m.orphans, _ = janitor.ListOrphans(m.svc.Cfg, rows, nil)
	var panes []tmux.Pane
	if m.svc.Tmux != nil {
		panes, _ = m.svc.Tmux.ListPanes()
		if ss, err := m.svc.Tmux.ListSessions(); err == nil {
			m.orphans = append(m.orphans, janitor.ListStraySessions(ss)...)
		}
	}
	m.idle = janitor.ListIdle(rows, panes, nil, time.Time{})
}

func (m janitorModel) Init() tea.Cmd { return nil }

func (m janitorModel) visiblePorts() []janitor.Port {
	if m.tab != 0 || m.filter == "" {
		return m.ports
	}
	var out []janitor.Port
	for _, p := range m.ports {
		if strings.Contains(strconv.Itoa(p.Port), m.filter) {
			out = append(out, p)
		}
	}
	return out
}

func (m janitorModel) rowCount() int {
	switch m.tab {
	case 1:
		return len(m.orphans)
	case 2:
		return len(m.idle)
	default:
		return len(m.visiblePorts())
	}
}

func (m *janitorModel) clampCursor() {
	n := m.rowCount()
	if n == 0 {
		m.cursor = 0
		return
	}
	if m.cursor >= n {
		m.cursor = n - 1
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
}

func (m *janitorModel) cycleTab(delta int) {
	n := len(janitorTabNames)
	m.tab = (m.tab + delta%n + n) % n
	m.cursor = 0
	m.filtering = false
}

func (m janitorModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
	case tea.KeyMsg:
		if m.confirm {
			switch msg.String() {
			case "y", "enter":
				if m.tab == 0 {
					ports := m.visiblePorts()
					if m.cursor < len(ports) {
						_ = janitor.KillTree(ports[m.cursor].PID)
					}
				}
				if m.tab == 1 && m.cursor < len(m.orphans) {
					o := m.orphans[m.cursor]
					if o.Session != "" {
						if m.svc.Tmux != nil {
							_ = m.svc.Tmux.KillSession(o.Session)
						}
					} else {
						_ = janitor.KillTree(o.PID)
					}
				}
				if m.tab == 2 && m.cursor < len(m.idle) {
					_ = m.svc.RemoveSession(m.idle[m.cursor].Ref)
				}
				m.confirm = false
				m.refresh()
			default:
				m.confirm = false
			}
			return m, nil
		}
		if m.filtering && m.tab == 0 {
			switch msg.String() {
			case "esc":
				m.filtering = false
				m.filter = ""
				m.clampCursor()
				return m, nil
			case "backspace":
				if m.filter != "" {
					m.filter = m.filter[:len(m.filter)-1]
				}
				m.clampCursor()
				return m, nil
			case "enter":
				m.filtering = false
				return m, nil
			default:
				if len(msg.Runes) == 1 && msg.Runes[0] >= '0' && msg.Runes[0] <= '9' {
					m.filter += string(msg.Runes)
					m.clampCursor()
					return m, nil
				}
			}
		}
		switch msg.String() {
		case "esc", "q", "ctrl+c":
			return m, closeCmd(m.embedded)
		case "/":
			if m.tab == 0 {
				m.filtering = true
			}
		case "tab", "right", "l":
			m.cycleTab(1)
		case "left", "h":
			m.cycleTab(-1)
		case "up", "k":
			if m.cursor > 0 {
				m.cursor--
			}
		case "down", "j":
			if m.cursor < m.rowCount()-1 {
				m.cursor++
			}
		case "x":
			m.confirm = true
		case "a":
			if m.tab == 1 && m.cursor < len(m.orphans) {
				o := m.orphans[m.cursor]
				if o.Session != "" {
					m.err = "cannot adopt a tmux session"
					break
				}
				_, err := janitor.Adopt(m.svc.DB, o.Project, "", o.PID, o.Cwd, o.Name)
				if err != nil {
					m.err = err.Error()
				}
				m.refresh()
			}
		case "enter":
			if m.tab == 0 {
				ports := m.visiblePorts()
				if m.cursor < len(ports) {
					p := ports[m.cursor]
					m.detail = fmt.Sprintf(":%d pid=%d owner=%s cmd=%s hosts=%s", p.Port, p.PID, p.Owner, p.Cmd, strings.Join(p.Hosts, ", "))
				}
			}
			if m.tab == 1 && m.cursor < len(m.orphans) {
				o := m.orphans[m.cursor]
				m.detail = fmt.Sprintf("pid=%d %s cwd=%s project=%s", o.PID, o.Name, o.Cwd, o.Project)
			}
			if m.tab == 2 && m.cursor < len(m.idle) {
				id := m.idle[m.cursor]
				m.detail = fmt.Sprintf("%s idle %s (hint: d in sessions or x here)", id.Ref, id.IdleFor.Round(time.Minute))
			}
		}
	}
	return m, nil
}

func (m janitorModel) View() string {
	var b strings.Builder
	tab := janitorTabNames[0]
	if m.tab >= 0 && m.tab < len(janitorTabNames) {
		tab = janitorTabNames[m.tab]
	}
	b.WriteString(renderHeader("janitor", tab, m.width) + "\n")
	if m.confirm {
		b.WriteString(errStyle.Render("kill selected? [y/n]") + "\n")
	}
	switch m.tab {
	case 0:
		if m.filtering || m.filter != "" {
			b.WriteString(mutedStyle.Render("filter: "+m.filter) + "\n")
		}
		ports := m.visiblePorts()
		raw := make([][]string, 0, len(ports))
		for i, p := range ports {
			cur := " "
			if i == m.cursor {
				cur = ">"
			}
			raw = append(raw, []string{
				cur,
				fmt.Sprintf(":%d", p.Port),
				fmt.Sprintf("%d", p.PID),
				p.Owner,
				p.Cmd,
				strings.Join(p.Hosts, ","),
			})
		}
		w := m.width
		if w == 0 {
			w = 80
		}
		aligned := alignRows(raw, w, shrinkCol{Col: 4, Min: 1})
		for i, cells := range aligned {
			if i == m.cursor {
				cells[0] = selStyle.Render(cells[0])
				for j := 1; j < len(cells); j++ {
					cells[j] = selStyle.Render(cells[j])
				}
			}
			b.WriteString(fitLine(cells, w) + "\n")
		}
	case 1:
		raw := make([][]string, 0, len(m.orphans))
		for i, o := range m.orphans {
			cur := " "
			if i == m.cursor {
				cur = ">"
			}
			raw = append(raw, []string{cur, o.Name, fmt.Sprintf("%d", o.PID), o.Project, o.Cwd})
		}
		w := m.width
		if w == 0 {
			w = 80
		}
		aligned := alignRows(raw, w, shrinkCol{Col: 4, Min: 1})
		for i, cells := range aligned {
			if i == m.cursor {
				for j := range cells {
					cells[j] = selStyle.Render(cells[j])
				}
			}
			b.WriteString(fitLine(cells, w) + "\n")
		}
	default:
		if len(m.idle) == 0 {
			b.WriteString(mutedStyle.Render("no idle sessions (2h+, no child process)") + "\n")
		}
		for i, id := range m.idle {
			cur := "  "
			st := lipgloss.NewStyle()
			if i == m.cursor {
				cur = "▸ "
				st = selStyle
			}
			b.WriteString(st.Render(fmt.Sprintf("%s%s  idle %s", cur, id.Ref, id.IdleFor.Round(time.Minute))) + "\n")
		}
	}
	if m.detail != "" {
		b.WriteString("\n" + mutedStyle.Render(m.detail) + "\n")
	}
	b.WriteString("\n" + renderError(m.err) + "\n")
	b.WriteString(renderHelp([]string{"tab ports/orphans/idle", "x kill", "a adopt", "enter details", "/ filter", "esc/q"}, m.width))
	return b.String()
}
