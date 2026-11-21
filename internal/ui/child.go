package ui

import tea "github.com/charmbracelet/bubbletea"

type childDoneMsg struct{}

func closeCmd(embedded bool) tea.Cmd {
	if embedded {
		return func() tea.Msg { return childDoneMsg{} }
	}
	return tea.Quit
}
