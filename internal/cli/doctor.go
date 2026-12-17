package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/muesli/termenv"

	"github.com/arthurdaquinosilva/tmr/internal/fail"
	"github.com/arthurdaquinosilva/tmr/internal/model"
	"github.com/arthurdaquinosilva/tmr/internal/store"
	"github.com/arthurdaquinosilva/tmr/internal/track"
	"github.com/arthurdaquinosilva/tmr/internal/when"
	"github.com/arthurdaquinosilva/tuikit/chrome"
	"github.com/arthurdaquinosilva/tuikit/format"

	"github.com/charmbracelet/lipgloss"
)

// cmdDoctor checks what tmr depends on and explains what it finds: the data
// file, the copies that undo needs, the lock and the terminal. It changes
// nothing, and fails when tmr cannot work as things are.
func cmdDoctor(c *Ctx) error {
	p := func(label, format string, a ...any) {
		fmt.Fprintf(c.Stdout, "%-10s%s\n", label, fmt.Sprintf(format, a...))
	}
	c.Print("tmr doctor: what tmr finds, and what it means", "")
	bad := 0
	fault := func(label, format string, a ...any) { bad++; p(label, "✗ "+format, a...) }

	why := "the default"
	if os.Getenv("TMR_HOME") != "" {
		why = "from TMR_HOME"
	} else if os.Getenv("XDG_CONFIG_HOME") != "" {
		why = "from XDG_CONFIG_HOME"
	}
	path := c.Store.DBPath()
	p("Data", "%s (%s)", path, why)
	fi, err := os.Stat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		p("", "· not there yet: the first task creates it")
	case err != nil:
		fault("", "%v", err)
	default:
		doctorData(c, fi, p, fault)
	}
	if dir, err := os.Stat(c.Store.Dir); err == nil && !writable(c.Store.Dir) {
		fault("", "%s (%s) cannot be written to, so nothing can be saved", c.Store.Dir, dir.Mode().Perm())
	}
	fmt.Fprintln(c.Stdout)

	if data, err := os.ReadFile(c.Store.BackupPath()); err == nil {
		if _, err := store.Parse(data, c.Store.BackupPath(), c.Store.BackupPath()); err != nil {
			p("Backup", "! %s cannot be read; the next change replaces it", c.Store.BackupPath())
		} else {
			p("Backup", "✓ %s: the version before the last change", c.Store.BackupPath())
		}
	} else {
		p("Backup", "· none yet: every change leaves the version before it")
	}
	h := c.Store.ReadHistory()
	missing := 0
	for _, e := range append(append([]store.Entry{}, h.Undo...), h.Redo...) {
		if _, err := os.Stat(filepath.Join(c.Store.HistoryDir(), e.File)); err != nil {
			missing++
		}
	}
	p("History", "%s to undo, %d to redo (the last %d are kept)", pluralize(len(h.Undo), "change"), len(h.Redo), store.HistorySize)
	if missing > 0 {
		p("", "! %s missing from %s: undo stops there", pluralize(missing, "copy file"), c.Store.HistoryDir())
	}
	switch pid, age, stale, ok := c.Store.LockOwner(); {
	case !ok:
		p("Lock", "✓ free")
	case stale:
		p("Lock", "· left behind by process %d, which is gone; the next change removes it", pid)
	case age > time.Minute:
		p("Lock", "! held by process %d for %s; if that is not a tmr, delete %s", pid, when.Span(age), c.Store.LockPath())
	default:
		p("Lock", "held by process %d, a change is being saved", pid)
	}
	fmt.Fprintln(c.Stdout)

	if !c.StdoutTTY {
		p("Terminal", "· output is not a terminal, so it is plain and tmr ui cannot open")
	} else {
		w, r := c.Columns(), c.Rows()
		p("Terminal", "%d×%d, TERM=%s, %s", w, r, os.Getenv("TERM"), profileName(lipgloss.ColorProfile()))
		if w < chrome.MinWidth || r < chrome.MinHeight {
			p("", "! tmr ui needs at least %d×%d; printed output fits any width", chrome.MinWidth, chrome.MinHeight)
		}
	}
	if os.Getenv("NO_COLOR") != "" {
		p("", "· NO_COLOR is set: no colour unless the color setting is always")
	}
	if bad > 0 {
		return fail.New("%s found", pluralize(bad, "problem"))
	}
	return nil
}

func doctorData(c *Ctx, fi os.FileInfo, p, fault func(string, string, ...any)) {
	db, err := c.Store.Load()
	if err != nil {
		fault("", "%v", err)
		return
	}
	p("", "✓ readable: %s, %s, data format %d", pluralize(len(db.Tasks), "task"), format.Bytes(uint64(fi.Size())), store.SchemaVersion)
	if perm := fi.Mode().Perm(); perm&0o077 != 0 {
		p("", "! others on this computer can read it (%s); the next change makes it yours only", perm)
	} else {
		p("", "✓ only you can read it")
	}
	if n := len(db.ByStatus(model.Running)); n > 0 {
		p("Running", "%s", pluralize(n, "timer"))
	}
	for _, t := range track.Forgotten(db, c.Now) {
		p("", "%s", track.ForgottenLine(t, c.Now, db.Config))
	}
	if overlaps, future := oddSessions(db, c.Now); overlaps+future > 0 {
		if overlaps > 0 {
			p("Sessions", "! %s starting before the one before it ended, so that time counts twice (tmr log, tmr edit)", pluralize(overlaps, "session"))
		}
		if future > 0 {
			p("Sessions", "! %s in the future: was the clock changed?", pluralize(future, "session"))
		}
	}
}

// oddSessions counts sessions overlapping the previous one of the same task,
// and those that start after now.
func oddSessions(db *model.DB, now time.Time) (overlaps, future int) {
	for _, t := range db.Tasks {
		for i, s := range t.Sessions {
			if i > 0 && s.Start.Before(t.Sessions[i-1].End) {
				overlaps++
			}
			if s.Start.After(now.Add(time.Minute)) {
				future++
			}
		}
	}
	return overlaps, future
}

// writable reports whether files can be made in dir.
func writable(dir string) bool {
	f, err := os.CreateTemp(dir, ".doctor-*")
	if err != nil {
		return false
	}
	f.Close()
	return os.Remove(f.Name()) == nil
}

func profileName(p termenv.Profile) string {
	switch p {
	case termenv.TrueColor:
		return "16 million colours"
	case termenv.ANSI256:
		return "256 colours"
	case termenv.ANSI:
		return "16 colours"
	}
	return "no colour"
}
