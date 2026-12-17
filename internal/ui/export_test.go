package ui

import tea "github.com/charmbracelet/bubbletea"

// Reload reads the data now, as the clock does when the file changes.
func (m Model) Reload() Model {
	next, _ := m.Update(m.load()())
	return next.(Model)
}

// Tick lets a second pass, without waiting for the next.
func (m Model) Tick() Model {
	next, _ := m.Update(tickMsg{})
	return next.(Model)
}

// Toast, Detail and HelpText let tests see what a frame may cut.
func (m Model) Toast() string { return m.toast }
func (m Model) Detail() int   { return m.detail }
func HelpKeys() (keys []string) {
	for _, g := range helpGroups {
		for _, b := range g.Items {
			keys = append(keys, b.Keys)
		}
	}
	return keys
}

var _ tea.Model = Model{}
