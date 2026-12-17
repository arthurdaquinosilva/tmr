// Package cli is tmr's command line: the commands, their options and help,
// and what each prints. Run is the whole program but for the terminal it
// runs in, which Env describes, so tests drive it as a user would.
package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/x/term"

	"github.com/arthurdaquinosilva/tmr/internal/fail"
	"github.com/arthurdaquinosilva/tmr/internal/model"
	"github.com/arthurdaquinosilva/tmr/internal/out"
	"github.com/arthurdaquinosilva/tmr/internal/store"
	"github.com/arthurdaquinosilva/tmr/internal/track"
	"github.com/arthurdaquinosilva/tmr/internal/when"
)

// Env is where tmr runs: its streams, terminal, clock and data folder.
type Env struct {
	Stdout, Stderr io.Writer
	Stdin          io.Reader
	StdinTTY       bool
	StdoutTTY      bool
	Columns        func() int // the terminal's width; 0 when unknown (a pipe)
	Rows           func() int
	Now            func() time.Time
	Store          store.Store
	Version        string
	LockTimeout    time.Duration
}

// System is the Env of the process: its own streams and terminal, the real
// clock, and the data folder from the environment.
func System(version string) Env {
	isTTY := func(f *os.File) bool { return term.IsTerminal(f.Fd()) }
	size := func() (int, int) {
		w, h, err := term.GetSize(os.Stdout.Fd())
		if err != nil {
			return 0, 0
		}
		return w, h
	}
	env := Env{Stdout: os.Stdout, Stderr: os.Stderr, Stdin: os.Stdin, StdinTTY: isTTY(os.Stdin), StdoutTTY: isTTY(os.Stdout),
		Now: time.Now, Store: store.Default(), Version: version, LockTimeout: 15 * time.Second}
	env.Columns = func() int {
		if n, err := strconv.Atoi(os.Getenv("COLUMNS")); err == nil && n > 0 {
			return n // COLUMNS wins, e.g. for a pipe
		}
		if !env.StdoutTTY {
			return 0
		}
		w, _ := size()
		return w
	}
	env.Rows = func() int {
		if n, err := strconv.Atoi(os.Getenv("LINES")); err == nil && n > 0 {
			return n
		}
		_, h := size()
		return h
	}
	return env
}

// Ctx is one run of a command.
type Ctx struct {
	*Env
	Cmd   *Command
	DB    *model.DB
	Args  []string
	str   map[string]string
	flag  map[string]bool
	Now   time.Time
	Dirty bool
	Argv  []string // the command line, for the undo history
}

// S is a string option's value; "" when not given.
func (c *Ctx) S(name string) string { return c.str[name] }

// B is a flag's value.
func (c *Ctx) B(name string) bool { return c.flag[name] }

// Given reports whether a string option was given, even empty.
func (c *Ctx) Given(name string) bool { _, ok := c.str[name]; return ok }

// Term is the terminal's width, 0 when unknown.
func (c *Ctx) Term() int { return c.Columns() }

// Print writes lines to stdout.
func (c *Ctx) Print(lines ...string) {
	for _, l := range lines {
		fmt.Fprintln(c.Stdout, l)
	}
}

// Note writes lines to stderr.
func (c *Ctx) Note(lines ...string) {
	for _, l := range lines {
		fmt.Fprintln(c.Stderr, l)
	}
}

// Apply prints what an action did and marks the data changed if it was.
func (c *Ctx) Apply(r track.Result, err error) error {
	c.Print(r.Out...)
	c.Note(r.Err...)
	if r.Changed {
		c.Dirty = true
	}
	return err
}

// Cfg is the settings.
func (c *Ctx) Cfg() model.Config { return c.DB.Config }

// Range is the range options as a track.RangeFlags.
func (c *Ctx) Range() track.RangeFlags {
	return track.RangeFlags{Today: c.B("today"), Week: c.B("week"), Month: c.B("month"), Last: c.S("last"), Since: c.S("since"), Until: c.S("until")}
}

// Filter reads the filter options: the pattern, statuses, range and sort.
func (c *Ctx) Filter(pattern string) (track.Filter, error) {
	statuses, err := track.ParseStatuses(c.S("status"))
	if err != nil {
		return track.Filter{}, err
	}
	r, err := track.ParseRange(c.Range(), c.Now, c.Cfg().DateFormat)
	if err != nil {
		return track.Filter{}, err
	}
	return track.Filter{Pattern: pattern, Statuses: statuses, Range: r, Sort: c.S("sort")}, nil
}

// errUsage is a mistake on the command line whose message ends in the help.
type errUsage struct{ msg string }

func (e errUsage) Error() string { return e.msg }

// parse reads argv against a command's options, the way Node's parseArgs
// does: options anywhere, --name value or --name=value, -x value or -xvalue,
// flags grouped (-yA), and -- ending the options.
func parse(cmd *Command, argv []string) (args []string, str map[string]string, flags map[string]bool, err error) {
	str, flags = map[string]string{}, map[string]bool{}
	byName := map[string]Opt{"help": {Name: "help", Short: "h"}}
	byShort := map[string]Opt{"h": byName["help"]}
	for _, o := range cmd.Opts {
		byName[o.Name] = o
		if o.Short != "" {
			byShort[o.Short] = o
		}
	}
	for i := 0; i < len(argv); i++ {
		a := argv[i]
		switch {
		case a == "--":
			return append(args, argv[i+1:]...), str, flags, nil
		case strings.HasPrefix(a, "--"):
			name, value, inline := strings.Cut(a[2:], "=")
			o, ok := byName[name]
			if !ok {
				return nil, nil, nil, fail.New("Unknown option '--%s'", name)
			}
			if o.Arg == "" {
				if inline {
					return nil, nil, nil, fail.New("Option '--%s' does not take a value", name)
				}
				flags[o.Name] = true
				continue
			}
			if !inline {
				if i+1 >= len(argv) {
					return nil, nil, nil, fail.New("Option '--%s %s' needs a value", name, o.Arg)
				}
				i++
				value = argv[i]
			}
			str[o.Name] = value
		case strings.HasPrefix(a, "-") && len(a) > 1:
			group := []rune(a[1:])
			for k := 0; k < len(group); k++ {
				o, ok := byShort[string(group[k])]
				if !ok {
					return nil, nil, nil, fail.New("Unknown option '-%c'", group[k])
				}
				if o.Arg == "" {
					flags[o.Name] = true
					continue
				}
				value := string(group[k+1:])
				if value == "" {
					if i+1 >= len(argv) {
						return nil, nil, nil, fail.New("Option '-%s, --%s %s' needs a value", o.Short, o.Name, o.Arg)
					}
					i++
					value = argv[i]
				}
				str[o.Name] = value
				break
			}
		default:
			args = append(args, a)
		}
	}
	return args, str, flags, nil
}

var rePlainArg = regexp.MustCompile(`^[\w@%+=:,./-]+$`)

// commandLine is the command as typed, for the undo history:
// tmr start "Big Task" --at 9:00.
func commandLine(argv []string) string {
	parts := []string{"tmr"}
	for _, a := range argv {
		if rePlainArg.MatchString(a) {
			parts = append(parts, a)
		} else {
			parts = append(parts, `"`+regexp.MustCompile("([\"\\\\$`])").ReplaceAllString(a, `\$1`)+`"`)
		}
	}
	return strings.Join(parts, " ")
}

// suggest is the command closest to a mistyped word, or "".
func suggest(word string) string {
	var names []string
	for _, c := range Commands {
		if !c.Hidden {
			names = append(names, c.Name)
			names = append(names, c.Aliases...)
		}
	}
	best, dist := "", 3
	for _, n := range names {
		if d := distance(word, n); d < dist {
			best, dist = n, d
		}
	}
	return best
}

func distance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur := make([]int, len(rb)+1)
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			sub := 1
			if ra[i-1] == rb[j-1] {
				sub = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+sub)
		}
		prev = cur
	}
	return prev[len(rb)]
}

// Exit statuses.
const (
	ExitOK    = 0
	ExitError = 1 // a mistake or situation the user can fix
	ExitBug   = 2 // anything else
)

// Run runs tmr with argv (without the program's name) and returns its exit
// status.
func Run(argv []string, env Env) (status int) {
	colorFlag := ""
	var rest []string
	for _, a := range argv { // global colour flags can appear anywhere
		switch a {
		case "--no-color":
			colorFlag = "never"
		case "--color":
			colorFlag = "always"
		default:
			rest = append(rest, a)
		}
	}
	argv = rest
	setColor := func(mode string, cfg model.Config) {
		if colorFlag != "" {
			mode = colorFlag
		}
		_ = out.Setup(out.Options{Color: mode, Theme: cfg.Theme, Cards: cfg.Cards, TTY: env.StdoutTTY})
	}
	setColor("auto", model.Defaults())

	defer func() {
		if r := recover(); r != nil {
			fmt.Fprintf(env.Stderr, "%s %v\n", out.Bad("✖"), r)
			fmt.Fprintf(env.Stderr, "%s This is a bug in tmr. Please report it with the message above.\n", out.Bad("✖"))
			status = ExitBug
		}
	}()
	err := run(argv, env, setColor)
	if err == nil {
		return ExitOK
	}
	var u errUsage
	var f *fail.Error
	switch {
	case errors.As(err, &u), errors.As(err, &f):
		fmt.Fprintf(env.Stderr, "%s %s\n", out.Bad("✖"), err)
		return ExitError
	}
	fmt.Fprintf(env.Stderr, "%s %v\n%s This is a bug in tmr. Please report it with the message above.\n", out.Bad("✖"), err, out.Bad("✖"))
	return ExitBug
}

func run(argv []string, env Env, setColor func(string, model.Config)) error {
	first := ""
	if len(argv) > 0 {
		first = argv[0]
	}
	switch first {
	case "-V", "--version", "version":
		fmt.Fprintln(env.Stdout, strings.TrimPrefix(env.Version, "v"))
		return nil
	case "-h", "--help":
		fmt.Fprintln(env.Stdout, mainHelp(env))
		return nil
	case "help":
		if len(argv) > 1 {
			if c := Find(argv[1]); c != nil && !c.Hidden {
				fmt.Fprintln(env.Stdout, commandHelp(c, env.Columns()))
				return nil
			}
		}
		fmt.Fprintln(env.Stdout, mainHelp(env))
		return nil
	}
	cmd := Find("status")
	var args []string
	if first != "" {
		if cmd = Find(first); cmd == nil {
			hint := ""
			if s := suggest(first); s != "" {
				hint = " Did you mean " + out.Key(s) + "?"
			}
			return fail.New("Unknown command %q.%s See: tmr --help", first, hint)
		}
		args = argv[1:]
	}
	pos, str, flags, err := parse(cmd, args)
	if err != nil {
		return errUsage{err.Error() + "\n\n" + commandHelp(cmd, env.Columns())}
	}
	if flags["help"] {
		fmt.Fprintln(env.Stdout, commandHelp(cmd, env.Columns()))
		return nil
	}
	if n := len(pos); n < cmd.Min {
		return errUsage{"Missing arguments.\n\n" + commandHelp(cmd, env.Columns())}
	} else if cmd.Max >= 0 && n > cmd.Max {
		return errUsage{"Too many arguments (quote names with spaces: \"My Task\").\n\n" + commandHelp(cmd, env.Columns())}
	}

	c := &Ctx{Env: &env, Cmd: cmd, Args: pos, str: str, flag: flags, Argv: argv}
	execute := func() error {
		c.Now = env.Now()
		if !cmd.NoDB {
			db, err := env.Store.Load()
			if err != nil {
				return err
			}
			c.DB = db
			setColor(db.Config.Color, db.Config)
		} else if db, err := env.Store.Load(); err == nil {
			setColor(db.Config.Color, db.Config) // for its settings only
		}
		if err := cmd.Run(c); err != nil {
			return err
		}
		if c.Dirty {
			return env.Store.Save(c.DB, commandLine(argv))
		}
		return nil
	}
	if cmd.ReadOnly {
		return execute()
	}
	// Writers hold the lock for the whole read, change and write, so
	// concurrent runs can't lose each other's changes.
	unlock, err := env.Store.Lock(env.LockTimeout)
	if err != nil {
		return err
	}
	defer unlock()
	return execute()
}

// ───────────────────────── help ─────────────────────────

func label(c *Command) string {
	if len(c.Aliases) == 0 {
		return c.Name
	}
	shortest := slices.MinFunc(c.Aliases, func(a, b string) int { return len(a) - len(b) })
	return c.Name + ", " + shortest
}

func mainHelp(env Env) string {
	maxW := env.Columns()
	if maxW == 0 {
		maxW = 100
	}
	w := 0
	for _, c := range Commands {
		if !c.Hidden {
			w = max(w, len(label(c)))
		}
	}
	lines := []string{
		out.Logo.Line(0) + "  " + out.Bold("tmr") + " " + out.Muted(strings.TrimPrefix(env.Version, "v")) + out.Muted(" — time tracker for the terminal"),
		out.Logo.Line(1) + "  " + "tmr <command> [options]" + out.Muted(" · no command: status · tmr help <command>"),
	}
	for _, g := range Groups {
		lines = append(lines, "", out.Title(g))
		for _, c := range Commands {
			if c.Group == g && !c.Hidden {
				lines = append(lines, out.Clip("  "+out.Pad(out.Key(label(c)), w, out.Left)+"  "+c.Summary, maxW))
			}
		}
	}
	lines = append(lines, "",
		out.Muted("Tasks: a name (any case) or an id like t3 · +tag filters · -h on any command"),
		out.Muted("Statuses: ")+out.StatusBadge(model.Running)+" "+out.StatusBadge(model.Paused)+" "+out.StatusBadge(model.Idle)+" "+
			out.StatusBadge(model.Finished)+out.Muted(" · --no-color · -V version"))
	var wrapped []string
	for _, l := range lines {
		wrapped = append(wrapped, out.Wrap(l, maxW)...)
	}
	return strings.Join(wrapped, "\n")
}

func optFlag(o Opt) string {
	s := "    "
	if o.Short != "" {
		s = "-" + o.Short + ", "
	}
	s += "--" + o.Name
	if o.Arg != "" {
		s += " " + o.Arg
	}
	return s
}

func commandHelp(c *Command, cols int) string {
	usage := "tmr " + c.Name
	if c.Args != "" {
		usage += " " + c.Args
	}
	if len(c.Opts) > 0 {
		usage += " [options]"
	}
	lines := []string{out.Title("Usage:") + " " + usage, "", "  " + c.Summary}
	if len(c.Aliases) > 0 {
		lines = append(lines, "", out.Title("Aliases:")+" "+strings.Join(c.Aliases, ", "))
	}
	if len(c.Opts) > 0 {
		w := 0
		for _, o := range c.Opts {
			w = max(w, len(optFlag(o)))
		}
		lines = append(lines, "", out.Title("Options"))
		for _, o := range c.Opts {
			lines = append(lines, "  "+out.Pad(optFlag(o), w, out.Left)+"  "+o.Desc)
		}
	}
	if len(c.Examples) > 0 {
		lines = append(lines, "", out.Title("Examples"))
		for _, ex := range c.Examples {
			lines = append(lines, "  "+out.Muted("$")+" "+ex)
		}
	}
	var wrapped []string
	for _, l := range lines {
		wrapped = append(wrapped, out.Wrap(l, cols)...)
	}
	return strings.Join(wrapped, "\n")
}

// ───────────────────────── shared by commands ─────────────────────────

// stamp is a moment with its date, or — for none.
func (c *Ctx) stamp(t time.Time) string { return track.Stamp(t, c.Cfg(), false) }

// pluralize is "1 task", "2 tasks".
func pluralize(n int, noun string) string { return track.Count(n, noun) }

// short is the compact duration.
func short(d time.Duration) string { return when.Compact(d) }
