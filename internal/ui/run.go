package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// Run opens the app and returns when it is closed. If it panics, what is
// needed to find out why is written to a file in crashDir, which the error
// names.
func Run(o Options, crashDir string) error {
	report := ""
	write := func(r any, stack []byte) { report = writeCrash(crashDir, o.Version, r, stack) }
	_, err := tea.NewProgram(guarded{New(o), write}, tea.WithAltScreen(), tea.WithMouseCellMotion()).Run()
	if err != nil && report != "" {
		return fmt.Errorf("tmr ui crashed (%w). Your data is safe. The report is in %s", err, report)
	}
	return err
}

// guarded writes a crash report when the app panics, and lets the panic go on
// to Bubble Tea, which puts the terminal back.
type guarded struct {
	Model
	write func(r any, stack []byte)
}

func (g guarded) Init() tea.Cmd { return g.guard(g.Model.Init()) }

func (g guarded) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	defer g.recover()
	m, cmd := g.Model.Update(msg)
	g.Model = m.(Model)
	return g, g.guard(cmd)
}

func (g guarded) View() string {
	defer g.recover()
	return g.Model.View()
}

// guard does the same for a command, which runs on a goroutine of its own,
// and for those in the batch it may return.
func (g guarded) guard(cmd tea.Cmd) tea.Cmd {
	if cmd == nil {
		return nil
	}
	return func() tea.Msg {
		defer g.recover()
		msg := cmd()
		if batch, ok := msg.(tea.BatchMsg); ok {
			for i := range batch {
				batch[i] = g.guard(batch[i])
			}
		}
		return msg
	}
}

func (g guarded) recover() {
	if r := recover(); r != nil {
		g.write(r, debug.Stack())
		panic(r)
	}
}

// writeCrash keeps the panic and its stack in a file only its owner can read,
// and returns its path; "" when it could not be written.
func writeCrash(dir, version string, r any, stack []byte) string {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return ""
	}
	now := time.Now()
	path := filepath.Join(dir, "crash-"+now.Format("20060102-150405")+".txt")
	text := fmt.Sprintf("tmr %s, %s, %s/%s, %s\n\npanic: %v\n\n%s", version, runtime.Version(), runtime.GOOS, runtime.GOARCH, now.Format(time.RFC3339), r, stack)
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		return ""
	}
	return path
}
