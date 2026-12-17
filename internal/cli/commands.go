package cli

// Opt is one option of a command.
type Opt struct {
	Name  string // --name
	Short string // -s; may be empty
	Arg   string // the value's placeholder; empty for a flag
	Desc  string
}

// Command is one of tmr's commands.
type Command struct {
	Group    string
	Name     string
	Aliases  []string
	Args     string
	Summary  string
	Opts     []Opt
	Min, Max int // positional arguments; Max -1 is no limit
	Run      func(*Ctx) error
	ReadOnly bool // needs no lock
	NoDB     bool // reads no data file before running
	Hidden   bool
	Examples []string
}

var at = Opt{"at", "a", "<time>", `When it happened: 10:30, 15m (= 15 min ago), "2026-11-21 10:30"`}

var planOpts = []Opt{
	{"due", "", "<when>", `Deadline: 18:00, tomorrow, "fri 18:00", "05/12 18:00", 3d (from now)`},
	{"target", "", "<dur>", "Hours this task should get, if not the threshold, e.g. 12h"},
	{"estimate", "", "<dur>", "Same as --target (older name)"},
}

var filters = []Opt{
	{"status", "s", "<list>", "Only these statuses: running,paused,idle,finished"},
	{"today", "t", "", "Only time tracked today"},
	{"week", "w", "", "Only time tracked this week"},
	{"month", "m", "", "Only time tracked this month"},
	{"last", "l", "<dur>", "Only the last <dur>, up to now: 1h, 30m, 2d"},
	{"since", "", "<when>", "From: today, yesterday, week, month, 7d, 21/11, 2026-11-01, 10:30, \"2026-11-21 10:30\", 2h (ago)"},
	{"until", "", "<when>", "Up to: a date (includes that whole day) or a time like --since"},
	{"sort", "", "<by>", "status (default), recent, name, time"},
}

// deleteFilters read differently: delete matches tasks by when they started.
var deleteFilters = []Opt{
	filters[0],
	{"today", "t", "", "Only tasks that started today"},
	{"week", "w", "", "Only tasks that started this week"},
	{"month", "m", "", "Only tasks that started this month"},
	{"last", "l", "<dur>", "Only tasks that started in the last <dur>: 1h, 30m, 2d"},
	{"since", "", "<when>", "Only tasks that started from: a date, 10:30, \"2026-11-21 10:30\", 2h (ago)"},
	{"until", "", "<when>", "Only tasks that started up to: a date (whole day) or a time"},
	filters[7],
}

var adjustOpts = []Opt{
	{"all", "A", "", "Every unfinished task (then give only <time> [note])"},
	{"status", "s", "<list>", "With --all: only these statuses, e.g. running or finished"},
}

var uiOpts = []Opt{
	{"theme", "", "<name>", "Colour theme: dark, light, colorblind or mono (default: the theme setting)"},
	{"cards", "", "<style>", "Cards: bordered or filled (default: the cards setting)"},
	{"demo", "", "", "Show made-up tasks instead of yours (nothing is saved)"},
}

func join(lists ...[]Opt) []Opt {
	var out []Opt
	for _, l := range lists {
		out = append(out, l...)
	}
	return out
}

// Groups are the sections of tmr help, in order.
var Groups = []string{"Tracking", "Reports", "Planning", "Editing", "Setup"}

// Commands is every command, as tmr help lists them.
var Commands []*Command

func init() {
	Commands = []*Command{
		// Tracking
		{Group: "Tracking", Name: "start", Aliases: []string{"s"}, Args: "<task> [description...] [+tag...]",
			Summary: "Start a task (resumes it if it already exists; -A = every paused and idle task)",
			Opts: join([]Opt{at, {"exclusive", "x", "", "Pause every other running task first"},
				{"all", "A", "", "Start every paused and idle task (finished ones stay finished)"}}, planOpts),
			Max: -1, Run: cmdStart,
			Examples: []string{`tmr start "Database Task" "index tuning"`, "tmr s api --at 9:15", "tmr s api -x", "tmr start --all", `tmr s api --due "fri 18:00" --target 12h`}},
		{Group: "Tracking", Name: "new", Aliases: []string{"create", "n"}, Args: "<task> [description...] [+tag...]",
			Summary: "Create a task without starting it (it stays idle)", Opts: planOpts, Min: 1, Max: -1, Run: cmdNew,
			Examples: []string{`tmr new "Database Task" "index tuning"`, "tmr n api && tmr start api", `tmr n api --due "05/12 18:00" --target 12h`}},
		{Group: "Tracking", Name: "switch", Aliases: []string{"sw"}, Args: "<task> [description...]",
			Summary: "Pause whatever is running and start/resume this task", Opts: []Opt{at}, Min: 1, Max: -1, Run: cmdSwitch,
			Examples: []string{`tmr switch "Git Task"`}},
		{Group: "Tracking", Name: "pause", Aliases: []string{"p"}, Args: "[task]",
			Summary: "Pause a task (no task = pause everything running)", Opts: []Opt{at}, Max: 1, Run: cmdPause,
			Examples: []string{"tmr pause", "tmr p api --at 15m"}},
		{Group: "Tracking", Name: "resume", Aliases: []string{"unpause", "up"}, Args: "[task]",
			Summary: "Resume a paused task (no task = the last one paused, -A = all paused together)",
			Opts:    []Opt{at, {"all", "A", "", "Resume every task paused together last time (e.g. by tmr pause)"}}, Max: 1, Run: cmdResume,
			Examples: []string{"tmr resume", "tmr up api", "tmr pause && tmr up --all"}},
		{Group: "Tracking", Name: "finish", Aliases: []string{"f", "stop"}, Args: "[task] [description...]",
			Summary: "Mark a task as finished (no task = the one running)", Opts: []Opt{at}, Max: -1, Run: cmdFinish,
			Examples: []string{`tmr finish api "shipped v2"`, "tmr f"}},
		{Group: "Tracking", Name: "cancel", Aliases: []string{"discard"}, Args: "[task]",
			Summary: "Throw away the running session (started by mistake)", Max: 1, Run: cmdCancel},
		{Group: "Tracking", Name: "status", Aliases: []string{"st"},
			Summary: "What is running and paused right now (default command, -w = live)",
			Opts: []Opt{{"watch", "w", "", "Live view: opens tmr ui on Now"}, {"all", "A", "", "Include idle and finished tasks"},
				{"short", "", "", "One line for shell prompts / tmux (empty when idle)"}, {"json", "", "", "Machine-readable output"}},
			Max: 0, Run: cmdStatus, ReadOnly: true,
			Examples: []string{"tmr", "tmr st -w", "tmr st --short", "tmr st --json | jq .today"}},
		{Group: "Tracking", Name: "ui", Aliases: []string{"dash", "app"},
			Summary: "The full-screen app: live clocks, reports and deadlines; start, pause and edit",
			Opts:    join([]Opt{{"tab", "", "<view>", "Open on now, report, sheet, deadlines or learn"}}, uiOpts),
			Max:     0, Run: cmdUI, ReadOnly: true,
			Examples: []string{"tmr ui", "tmr ui --tab sheet", "tmr ui --demo --theme light"}},
		// Reports
		{Group: "Reports", Name: "report", Aliases: []string{"r", "list", "ls"}, Args: "[filter]",
			Summary: "Table of tasks with status, dates and durations (-W = live)",
			Opts: join(filters, []Opt{
				{"rate", "", "<n>", "Hourly rate, adds an Amount column"},
				{"round", "", "<dur>", "Round each task up, e.g. 15m"},
				{"by", "", "<what>", "task (default) or tag: one row per tag"},
				{"json", "", "", "Machine-readable output (same as export -f json)"},
				{"watch", "W", "", "Live view: opens tmr ui on Report, with these filters (-w is --week)"}}),
			Max: 1, Run: cmdReport, ReadOnly: true,
			Examples: []string{"tmr report", "tmr r db", "tmr r +clientA", "tmr r --by tag --month", "tmr r --today", "tmr r -s running,paused",
				`tmr r "client-*" --since month --rate 80 --round 15m`, "tmr r --today --watch"}},
		{Group: "Reports", Name: "sheet", Aliases: []string{"ts", "timesheet"}, Args: "[filter]",
			Summary: "Timesheet: hours per task and day, this week unless a range is given",
			Opts: join(filters, []Opt{
				{"by", "", "<what>", "task (default) or tag: one row per tag"},
				{"rate", "", "<n>", "Hourly rate, adds an Amount column"},
				{"format", "f", "<fmt>", "Print as json, csv (hours as decimals) or md"},
				{"json", "", "", "Same as --format json"},
				{"output", "o", "<file>", "With --format: write to a file"},
				{"watch", "W", "", "Live view: opens tmr ui on Timesheet (-w is --week)"}}),
			Max: 1, Run: cmdSheet, ReadOnly: true,
			Examples: []string{"tmr sheet", "tmr ts --last 7d", "tmr ts --month          # one column per week", "tmr ts +clientA --since 01/12 --until 15/12",
				"tmr ts --by tag", "tmr ts -f csv -o week.csv"}},
		{Group: "Reports", Name: "log", Aliases: []string{"l"}, Args: "<task>",
			Summary: "Every session and adjustment of a task (-w = live)",
			Opts:    []Opt{{"watch", "w", "", "Live view: opens tmr ui on this task"}, {"json", "", "", "Machine-readable output"}},
			Min:     1, Max: 1, Run: cmdLog, ReadOnly: true, Examples: []string{"tmr log api", "tmr l api -w"}},
		{Group: "Reports", Name: "export", Aliases: []string{"e"}, Args: "[filter]", Summary: "Export tasks as json, csv or md",
			Opts: join([]Opt{{"format", "f", "<fmt>", "json (default), csv, md"}, {"output", "o", "<file>", "Write to a file instead of stdout"}}, filters,
				[]Opt{{"rate", "", "<n>", "Hourly rate, adds an amount (Amount column in md/csv)"}, {"round", "", "<dur>", "Round each task up, e.g. 15m"}}),
			Max: 1, Run: cmdExport, ReadOnly: true,
			Examples: []string{"tmr export -f md --week", "tmr e -f md --today -o today.md", "tmr e -f md --since month --rate 80 --round 15m", "tmr e -f csv -o hours.csv"}},
		// Planning
		{Group: "Planning", Name: "due", Aliases: []string{"deadline"}, Args: "[task] [when...]",
			Summary: "Show or set a deadline (no task = list them, -A = every unfinished task)",
			Opts: []Opt{{"clear", "", "", "Remove the deadline"}, {"all", "A", "", "Every unfinished task (then give only <when>)"},
				{"status", "s", "<list>", "With --all: only these statuses, e.g. running or idle"}, {"json", "", "", "With no task: the list as JSON"}},
			Max: -1, Run: cmdDue,
			Examples: []string{`tmr due api "05/12 18:00"`, "tmr due t3 fri 18:00", "tmr due api tomorrow", "tmr due api 3d", "tmr due api --clear",
				`tmr due --all "fri 18:00"`, "tmr due -A tomorrow -s idle", "tmr due", "tmr config parallel 2   # forecast 2 tasks worked at once"}},
		{Group: "Planning", Name: "target", Aliases: []string{"estimate", "est"}, Args: "[task] [time]",
			Summary: "Give a task its own target instead of the threshold, e.g. 12h (-A = all)",
			Opts: []Opt{{"clear", "", "", "Go back to the threshold"}, {"all", "A", "", "Every unfinished task (then give only <time>)"},
				{"status", "s", "<list>", "With --all: only these statuses, e.g. running or idle"}},
			Max: -1, Run: cmdTarget,
			Examples: []string{"tmr config threshold 8h   # the target of every task", "tmr target api 12h", "tmr target t3", "tmr target api --clear", "tmr target"}},
		// Editing
		{Group: "Editing", Name: "desc", Aliases: []string{"d", "description"}, Args: "<task> [text...]",
			Summary: "Show or set the description of a task", Opts: []Opt{{"clear", "", "", "Remove the description"}}, Min: 1, Max: -1, Run: cmdDesc},
		{Group: "Editing", Name: "edit", Aliases: []string{"ed"}, Args: "<task> <n|aN>",
			Summary: "Fix a session from tmr log: move its start/end, or --delete it",
			Opts: []Opt{{"start", "", "<time>", `New start: 9:00 (that day), "04/12 9:00", 15m (ago)`}, {"end", "", "<time>", "New end; also closes a running session"},
				{"delete", "", "", "Delete the session or adjustment"}},
			Min: 2, Max: 2, Run: cmdEdit,
			Examples: []string{"tmr log api                      # see the numbers", "tmr edit api 3 --end 18:00", "tmr edit t1 2 --start 9:15 --end 12:30",
				"tmr edit api 4 --delete", "tmr edit api a1 --delete"}},
		{Group: "Editing", Name: "tag", Aliases: []string{"tags"}, Args: "[task] [tags...]",
			Summary: "Tag a task (no task = every tag with its time; filter reports with +tag)",
			Opts:    join([]Opt{{"remove", "r", "", "Remove these tags instead"}, {"set", "", "", "Make these its only tags"}, {"clear", "", "", "Remove every tag of the task"}}, filters),
			Max:     -1, Run: cmdTag,
			Examples: []string{"tmr tag api clientA billable", `tmr start api "REST work" +clientA`, "tmr tag api -r billable", "tmr tag                 # time per tag",
				"tmr tag --month", "tmr r +clientA --month --rate 80"}},
		{Group: "Editing", Name: "rename", Aliases: []string{"mv"}, Args: "<task> <new name...>", Summary: "Rename a task", Min: 2, Max: -1, Run: cmdRename},
		{Group: "Editing", Name: "add", Args: "<task> <time> [note...]",
			Summary: "Add time to a task, e.g. 1h30m (creates it if needed; -A = all unfinished)", Opts: adjustOpts, Max: -1, Run: cmdAdd,
			Examples: []string{`tmr add api 1h30m "meeting, forgot to start"`, "tmr add t3 15m", `tmr add --all 30m "standup"`, "tmr add -A 10m -s running"}},
		{Group: "Editing", Name: "sub", Aliases: []string{"subtract"}, Args: "<task> <time> [note...]",
			Summary: "Subtract time from a task (-A = every unfinished task)", Opts: adjustOpts, Max: -1, Run: cmdSub,
			Examples: []string{`tmr sub api 15m "long lunch"`, "tmr sub t3 5m", `tmr sub --all 1h "lunch, forgot to pause"`}},
		{Group: "Editing", Name: "delete", Aliases: []string{"del", "rm"}, Args: "[task|filter]",
			Summary: "Delete tasks by name, status or range (asks first)",
			Opts:    join([]Opt{{"all", "", "", "Delete every task"}, {"yes", "y", "", "Do not ask for confirmation"}}, deleteFilters),
			Max:     1, Run: cmdDelete,
			Examples: []string{`tmr rm "Redis Task"`, "tmr rm --status finished", `tmr rm "tmp-*" -y`, "tmr rm --today", "tmr rm --last 1h", "tmr rm --month -s finished",
				"tmr rm --since 01/11 --until 15/11", "tmr rm --since 9:00 --until 10:30"}},
		{Group: "Editing", Name: "undo", Args: "[n]", Summary: "Undo the last change, or the last n (run again to go further back)",
			Max: 1, Run: cmdUndo, NoDB: true, Examples: []string{"tmr undo", "tmr undo 3", "tmr history"}},
		{Group: "Editing", Name: "redo", Args: "[n]", Summary: "Redo what undo undid", Max: 1, Run: cmdRedo, NoDB: true},
		{Group: "Editing", Name: "history", Aliases: []string{"hist"}, Summary: "The changes you can undo and redo, newest first",
			Opts: []Opt{{"json", "", "", "Machine-readable output"}}, Max: 0, Run: cmdHistory, NoDB: true, ReadOnly: true},
		// Setup
		{Group: "Setup", Name: "config", Aliases: []string{"configure", "configuration"}, Args: "[key] [value]", Summary: "Show or change settings",
			Opts: []Opt{{"unset", "", "", "Reset the key to its default"}, {"json", "", "", "Machine-readable output"}}, Max: 2, Run: cmdConfig,
			Examples: []string{"tmr config", "tmr config exclusive true", "tmr config rate 50", "tmr config parallel 2", "tmr config theme light", "tmr config round --unset"}},
		{Group: "Setup", Name: "doctor", Summary: "Check the data file, its lock and history, and the terminal; changes nothing",
			Max: 0, Run: cmdDoctor, NoDB: true, ReadOnly: true},
		{Group: "Setup", Name: "import", Args: "[file]", Summary: "Import tasks from the old `timer` (time-tracker-cli)",
			Opts: []Opt{{"dry-run", "n", "", "Show what would be imported"}, {"force", "", "", "Overwrite tasks that already exist"}}, Max: 1, Run: cmdImport},
		{Group: "Setup", Name: "completion", Args: "[zsh|bash|fish]", Summary: "Print a shell completion script", Max: 1, Run: cmdCompletion,
			NoDB: true, ReadOnly: true, Examples: []string{`echo 'source <(tmr completion zsh)' >> ~/.zshrc`}},
		{Name: "_complete", Max: -1, Hidden: true, ReadOnly: true, Run: cmdComplete},
	}
}

// Find is the command named word, or one of its aliases.
func Find(word string) *Command {
	for _, c := range Commands {
		if c.Name == word {
			return c
		}
		for _, a := range c.Aliases {
			if a == word {
				return c
			}
		}
	}
	return nil
}
