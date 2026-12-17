package cli

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/arthurdaquinosilva/tmr/internal/model"
)

const manFile = "../../docs/tmr.1"

// esc makes text safe in roff: backslashes, hyphens, quotes, leading dots.
func esc(s string) string {
	s = strings.NewReplacer(`\`, `\(rs`, "-", `\-`, "'", `\(aq`, "`", `\(ga`, `"`, `\(dq`, "⚑", "[flag]", "…", "...", "·", "|", "→", `\(->`).Replace(s)
	if strings.HasPrefix(s, ".") {
		s = `\&` + s
	}
	return s
}

// manPage is docs/tmr.1: the commands, options and settings come from the
// tables that tmr itself uses, so it cannot be out of date.
func manPage(header string) string {
	var b strings.Builder
	p := func(format string, a ...any) { fmt.Fprintf(&b, format+"\n", a...) }
	p("%s", header)
	p(`.\" Written by make man, from internal/cli. Edit man_test.go or commands.go instead.
.SH NAME
tmr \- a time tracker for the terminal
.SH SYNOPSIS
.B tmr
.RI [ command ]
.RI [ options ]
.SH DESCRIPTION
.B tmr
tracks the time you spend on tasks: which are running, paused, idle and
finished, how long each has taken, and whether it will make its deadline.
With no command it shows what is running and paused.
.PP
.B tmr ui
opens a full\-screen app with the same things, live, where a key starts,
pauses or edits the selected task. Press
.B ?
in it for every key.
.PP
A task is named by its name, in any case (quote spaces), or by its id, such as
.BR t3 .
A word starting with + is a tag.
.PP
A timer is two dates: nothing runs in the background, so it keeps counting
when the terminal is closed or the computer sleeps.
.SH COMMANDS`)
	for _, g := range Groups {
		p(".SS %s", g)
		for _, c := range Commands {
			if c.Group != g {
				continue
			}
			p(".TP")
			p(".B tmr %s %s", esc(c.Name), esc(c.Args))
			p("%s.", esc(strings.TrimSuffix(c.Summary, ".")))
			if len(c.Aliases) > 0 {
				p("Also: %s.", esc(strings.Join(c.Aliases, ", ")))
			}
			if len(c.Opts) > 0 {
				p(".RS")
				for _, o := range c.Opts {
					p(".TP")
					p(".B %s", esc(strings.TrimSpace(optFlag(o))))
					p("%s", esc(o.Desc))
				}
				p(".RE")
			}
		}
	}
	p(`.SH GLOBAL OPTIONS
.TP
.B \-h, \-\-help
Help, for tmr or for a command.
.TP
.B \-V, \-\-version
Print the version and exit.
.TP
.B \-\-color, \-\-no\-color
Colour the output, or do not, whatever the setting and the terminal.
.SH SETTINGS
Set with
.BR "tmr config key value" .`)
	for _, h := range configHelp {
		p(".TP")
		p(".B %s", esc(h.key))
		p("%s. Default: %s.", esc(h.desc), map[bool]string{true: "empty", false: esc(model.Show(model.Defaults().Get(h.key)))}[model.Show(model.Defaults().Get(h.key)) == ""])
	}
	p(`.SH FILES
.TP
.I ~/.config/tmr/db.json
The tasks and settings, as plain JSON that only you can read.
.TP
.I ~/.config/tmr/db.json.bak
The version before the last change.
.TP
.I ~/.config/tmr/history/
The versions before the last 100 changes, for
.B tmr undo
and
.BR "tmr redo" .
.TP
.I ~/.config/tmr/crash\-*.txt
Written if tmr ui crashes: the stack, to attach to a report.
.SH ENVIRONMENT
.TP
.B TMR_HOME
The data folder, instead of
.IR ~/.config/tmr .
.TP
.B XDG_CONFIG_HOME
The folder that holds tmr\(aqs, instead of
.IR ~/.config .
.TP
.B NO_COLOR
No colour.
.TP
.B FORCE_COLOR
Colour even when the output is not a terminal.
.TP
.B COLUMNS
The width to fit the output in; without it, output to a pipe is as wide as it needs.
.SH EXIT STATUS
0 on success, 1 for a mistake you can fix (an unknown task, a time that makes
no sense), 2 for a bug in tmr.
.SH EXAMPLES`)
	for _, ex := range [][2]string{
		{`tmr start api "REST work" +acme`, "Start a timer, creating the task if it is new."},
		{"tmr pause --at 20m", "Pause everything, as of 20 minutes ago."},
		{"tmr report +acme --month --rate 80 --round 15m", "What to bill a client this month."},
		{`tmr due api "fri 18:00"`, "Give it a deadline, and say whether it will fit."},
		{"tmr sheet -f csv -o week.csv", "This week, hours per task and day, for a spreadsheet."},
		{"tmr ui --demo", "Look around the app with made-up tasks."},
	} {
		p(".TP\n.B %s\n%s", esc(ex[0]), esc(ex[1]))
	}
	p(`.SH SEE ALSO
.BR grove (1),
.BR harbor (1),
.BR pulse (1)`)
	return b.String()
}

// TestManPage checks docs/tmr.1 is what the command table says; make man
// rewrites it.
func TestManPage(t *testing.T) {
	old, err := os.ReadFile(manFile)
	header := `.TH TMR 1 2026-12-17 "tmr" "User Commands"`
	if first, _, _ := strings.Cut(string(old), "\n"); regexp.MustCompile(`^\.TH TMR 1 `).MatchString(first) {
		header = first // its date is when it was released
	}
	want := manPage(header)
	if os.Getenv("TMR_MAN") != "" {
		if err := os.WriteFile(manFile, []byte(want), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	if err != nil || string(old) != want {
		t.Error("docs/tmr.1 is out of date: run make man")
	}
}
