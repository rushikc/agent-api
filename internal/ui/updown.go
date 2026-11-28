package ui

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/rushikesh/devhub/internal/core"
	"github.com/rushikesh/devhub/internal/profile"
	"github.com/rushikesh/devhub/internal/registry"
)

func RunUpDown(svc *core.Service) error {
	m := updownModel{svc: svc}
	m.refresh()
	_, err := tea.NewProgram(m, tea.WithAltScreen()).Run()
	return err
}

type updownModel struct {
	svc        *core.Service
	profiles   []profile.Profile
	up         map[string]int
	cursor     int
	err        string
	width      int
	log        string
	embedded   bool
	promptInit bool
}

func (m *updownModel) refresh() {
	m.profiles = profile.List(m.svc.Cfg)
	m.up = map[string]int{}
	if m.svc != nil && m.svc.DB != nil {
		rows, err := m.svc.DB.List(true)
		if err == nil {
			for _, r := range rows {
				if r.Kind == registry.KindShadow && r.Status == registry.StatusRunning {
					m.up[r.Project]++
				}
			}
		}
	}
	if m.cursor >= len(m.profiles) {
		m.cursor = len(m.profiles) - 1
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
}

func (m updownModel) current() (profile.Profile, bool) {
	if m.cursor < 0 || m.cursor >= len(m.profiles) {
		return profile.Profile{}, false
	}
	return m.profiles[m.cursor], true
}

func hasDevhubYAML(dir string) bool {
	if dir == "" {
		return false
	}
	_, err := os.Stat(filepath.Join(dir, "devhub.yaml"))
	return err == nil
}

func (m updownModel) stateOf(p profile.Profile) string {
	if n := m.up[p.Name]; n > 0 {
		return fmt.Sprintf("up (%d)", n)
	}
	if hasDevhubYAML(p.Path) {
		return "ready"
	}
	return "no devhub.yaml"
}

func (m *updownModel) clearStatus() {
	m.err = ""
	m.log = ""
}

func (m updownModel) Init() tea.Cmd { return nil }

func (m updownModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
	case tea.KeyMsg:
		switch msg.String() {
		case "esc":
			if m.promptInit {
				m.promptInit = false
				return m, nil
			}
			return m, closeCmd(m.embedded)
		case "q", "ctrl+c":
			if m.promptInit {
				m.promptInit = false
				return m, nil
			}
			return m, closeCmd(m.embedded)
		case "up", "k":
			if m.cursor > 0 {
				m.cursor--
			}
			m.clearStatus()
			m.promptInit = false
		case "down", "j":
			if m.cursor < len(m.profiles)-1 {
				m.cursor++
			}
			m.clearStatus()
			m.promptInit = false
		case "i":
			p, ok := m.current()
			if !ok {
				return m, nil
			}
			pr, err := profile.Init(p.Path, m.svc.Cfg)
			if err != nil {
				m.err = err.Error()
				return m, nil
			}
			_ = pr
			m.promptInit = false
			m.err = ""
			m.log = "wrote devhub.yaml, edit services then press enter"
			m.refresh()
		case "e":
			p, ok := m.current()
			if !ok {
				return m, nil
			}
			path := filepath.Join(p.Path, "devhub.yaml")
			if !hasDevhubYAML(p.Path) {
				m.err = "no devhub.yaml"
				return m, nil
			}
			_ = exec.Command("cursor", path).Start()
		case "u", "enter":
			p, ok := m.current()
			if !ok {
				return m, nil
			}
			if !hasDevhubYAML(p.Path) {
				m.promptInit = true
				m.err = ""
				m.log = ""
				return m, nil
			}
			pr, err := profile.Load(p.Path)
			if err != nil {
				m.err = err.Error()
				return m, nil
			}
			rows, err := profile.Up(m.svc, pr, true)
			if err != nil {
				m.err = err.Error()
			} else {
				m.log = fmt.Sprintf("up %d shadows", len(rows))
				m.err = ""
			}
			m.refresh()
		case "d":
			p, ok := m.current()
			if !ok {
				return m, nil
			}
			if m.up[p.Name] == 0 {
				m.log = "nothing running for " + p.Name
				m.err = ""
				return m, nil
			}
			if err := profile.Down(m.svc, p.Name, false); err != nil {
				m.err = err.Error()
			} else {
				m.log = "down " + p.Name
				m.err = ""
			}
			m.refresh()
		}
	}
	return m, nil
}

func (m updownModel) View() string {
	var b strings.Builder
	b.WriteString(renderHeader("profiles", "up / down", m.width) + "\n")
	if len(m.profiles) == 0 {
		b.WriteString(mutedStyle.Render("  no registered projects with a path") + "\n")
	}
	raw := make([][]string, 0, len(m.profiles))
	for i, p := range m.profiles {
		cur := " "
		if i == m.cursor {
			cur = ">"
		}
		raw = append(raw, []string{cur, p.Name, m.stateOf(p), p.Path})
	}
	w := m.width
	if w == 0 {
		w = 80
	}
	aligned := alignRows(raw, w, shrinkCol{Col: 3, Min: 1})
	for i, cells := range aligned {
		p := m.profiles[i]
		state := m.stateOf(p)
		if i == m.cursor {
			cells[0] = selStyle.Render(cells[0])
			cells[1] = selStyle.Render(cells[1])
		}
		if state == "no devhub.yaml" {
			cells[2] = dimStyle.Render(cells[2])
		} else if i == m.cursor {
			cells[2] = selStyle.Render(cells[2])
		} else {
			cells[2] = lipgloss.NewStyle().Render(cells[2])
		}
		b.WriteString(fitLine(cells, w) + "\n")
	}
	if m.promptInit {
		b.WriteString("\n" + mutedStyle.Render("no devhub.yaml, press i to create a starter, esc to cancel") + "\n")
	}
	if m.log != "" {
		b.WriteString("\n" + mutedStyle.Render(m.log) + "\n")
	}
	b.WriteString("\n" + renderError(m.err) + "\n")
	b.WriteString(helpStyle.Render("↑/↓ move · enter/u up · d down · i init · e edit · esc"))
	return b.String()
}
