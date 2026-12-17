package cli

import (
	"bufio"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/arthurdaquinosilva/tmr/internal/fail"
	"github.com/arthurdaquinosilva/tmr/internal/model"
	"github.com/arthurdaquinosilva/tmr/internal/out"
	"github.com/arthurdaquinosilva/tmr/internal/store"
	"github.com/arthurdaquinosilva/tmr/internal/track"
	"github.com/arthurdaquinosilva/tmr/internal/when"
)

func cmdDesc(c *Ctx) error {
	task, err := track.Require(c.DB, c.Args[0])
	if err != nil {
		return err
	}
	text := strings.TrimSpace(strings.Join(c.Args[1:], " "))
	if text == "" && !c.B("clear") {
		if task.Description != "" {
			c.Print(task.Description)
		} else {
			c.Print(out.Muted(`"` + task.Key + `" has no description`))
		}
		return nil
	}
	verb := "Updated description of"
	if c.B("clear") {
		text, verb = "", "Cleared description of"
	}
	task.Description = text
	c.Dirty = true
	c.Print(out.Good("✔") + " " + verb + " " + track.Name(task))
	return nil
}

func cmdTag(c *Ctx) error {
	if len(c.Args) == 0 {
		if c.B("remove") || c.B("set") || c.B("clear") {
			return fail.New("Say which task: tmr tag <task> --remove <tag>")
		}
		text, err := renderByTag(c)
		if err == nil {
			c.Print(text)
		}
		return err
	}
	task, err := track.Require(c.DB, c.Args[0])
	if err != nil {
		return err
	}
	var tags []string
	for _, w := range c.Args[1:] {
		for _, part := range regexp.MustCompile(`[\s,]+`).Split(w, -1) {
			if part == "" {
				continue
			}
			tag, err := track.ParseTag(part)
			if err != nil {
				return err
			}
			tags = append(tags, tag)
		}
	}
	plus := func(tags []string) string {
		var p []string
		for _, g := range tags {
			p = append(p, "+"+g)
		}
		return strings.Join(p, " ")
	}
	if n := len(slices.DeleteFunc([]bool{c.B("clear"), c.B("remove"), c.B("set")}, func(b bool) bool { return !b })); n > 1 {
		return fail.New("Use only one of --set, --remove, --clear")
	}
	switch {
	case c.B("clear"):
		if len(tags) > 0 {
			return fail.New("Give tags or --clear, not both")
		}
		if len(task.Tags) == 0 {
			c.Print(out.Muted(task.Key + " has no tags"))
			return nil
		}
		old := track.Tags(task, false)
		task.Tags = []string{}
		c.Dirty = true
		c.Print(out.Good("✔") + " Removed " + old + " from " + track.Name(task))
	case len(tags) == 0:
		if c.B("remove") || c.B("set") {
			return fail.New("Which tags? tmr tag <task> --remove clientA, or --set clientA billable")
		}
		if len(task.Tags) > 0 {
			c.Print(track.Tags(task, false))
		} else {
			c.Print(out.Muted(task.Key + " has no tags. Add some: tmr tag " + task.Ref() + " clientA billable"))
		}
	case c.B("set"):
		task.Tags = []string{}
		task.AddTags(tags)
		c.Dirty = true
		c.Print(out.Good("✔") + " Tagged " + track.Name(task) + " " + track.Tags(task, false))
	case c.B("remove"):
		var missing, removed []string
		for _, g := range tags {
			if task.HasTag(g) {
				removed = append(removed, g)
			} else {
				missing = append(missing, g)
			}
		}
		if len(removed) == 0 {
			return fail.New("%s doesn't have %s", task.Key, plus(missing))
		}
		task.Tags = slices.DeleteFunc(task.Tags, func(g string) bool {
			return slices.ContainsFunc(tags, func(x string) bool { return strings.EqualFold(x, g) })
		})
		c.Dirty = true
		now := ""
		if len(task.Tags) > 0 {
			now = out.Muted(" · now " + track.Tags(task, true))
		}
		c.Print(out.Good("✔") + " Removed " + plus(removed) + " from " + track.Name(task) + now)
	default:
		if added := task.AddTags(tags); len(added) == 0 {
			c.Print(out.Muted(task.Key + " already has " + plus(tags)))
			return nil
		}
		c.Dirty = true
		c.Print(out.Good("✔") + " Tagged " + track.Name(task) + " " + track.Tags(task, false))
	}
	return nil
}

// sessionText is "09:00–12:30 (3h 30m)", with dates when not today or
// spanning days.
func sessionText(s model.Session, c *Ctx) string {
	cfg := c.Cfg()
	end := out.Good("now")
	if !s.End.IsZero() {
		end = track.ClockOrDate(s.End, c.Now, cfg)
		if when.StartOfDay(s.End).Equal(when.StartOfDay(s.Start)) {
			end = when.Time(s.End)
		}
	}
	return track.ClockOrDate(s.Start, c.Now, cfg) + "–" + end + " " + out.Muted("("+short(s.Dur(c.Now, nil))+")")
}

var (
	reAdjRef = regexp.MustCompile(`^a(\d+)$`)
	reSesRef = regexp.MustCompile(`^#?(\d+)$`)
	reClock  = regexp.MustCompile(`^\d{1,2}:\d{2}$`)
)

// cmdEdit fixes a session (1, 2… as in tmr log) or adjustment (a1, a2…):
// moves its start or end, or deletes it.
func cmdEdit(c *Ctx) error {
	cfg := c.Cfg()
	task, err := track.Require(c.DB, c.Args[0])
	if err != nil {
		return err
	}
	ref := strings.ToLower(c.Args[1])
	adj, ses := reAdjRef.FindStringSubmatch(ref), reSesRef.FindStringSubmatch(ref)
	if adj == nil && ses == nil {
		return fail.New("Say which entry: a session number (1, 2…) or an adjustment (a1, a2…), as shown by tmr log %s", task.Ref())
	}
	totalLine := func() string { return out.Muted("· total " + short(task.Total(c.Now, nil))) }
	if adj != nil {
		i, _ := strconv.Atoi(adj[1])
		if i < 1 || i > len(task.Adjustments) {
			return fail.New("%s has no adjustment a%d (it has %d). See: tmr log %s", task.Key, i, len(task.Adjustments), task.Ref())
		}
		a := task.Adjustments[i-1]
		if c.S("start") != "" || c.S("end") != "" {
			return fail.New("Adjustments have no start or end; delete it and add a new one: tmr add / tmr sub")
		}
		sign := "+"
		if a.D < 0 {
			sign = "−"
		}
		text := sign + short(abs(a.D))
		if a.Note != "" {
			text += ` "` + a.Note + `"`
		}
		if !c.B("delete") {
			c.Print(fmt.Sprintf("a%d of %s: %s %s", i, track.Name(task), text, out.Muted("on "+when.Date(a.At, cfg.DateFormat, false))))
			return nil
		}
		if task.Total(c.Now, nil)-a.D < 0 {
			return fail.New("Deleting it would leave %s below zero", task.Key)
		}
		task.Adjustments = slices.Delete(task.Adjustments, i-1, i)
		c.Dirty = true
		c.Print(fmt.Sprintf("%s Deleted adjustment a%d (%s) of %s %s", out.Bad("✖"), i, text, track.Name(task), out.Muted("· total "+short(task.Total(c.Now, nil))+" · tmr undo brings it back")))
		return nil
	}
	i, _ := strconv.Atoi(ses[1])
	if i < 1 || i > len(task.Sessions) {
		return fail.New("%s has no session %d (it has %d). See: tmr log %s", task.Key, i, len(task.Sessions), task.Ref())
	}
	s := &task.Sessions[i-1]
	before := sessionText(*s, c)
	if c.B("delete") {
		if c.S("start") != "" || c.S("end") != "" {
			return fail.New("Give --delete or new times, not both")
		}
		task.Sessions = slices.Delete(task.Sessions, i-1, i)
		c.Dirty = true
		c.Print(fmt.Sprintf("%s Deleted session %d of %s: %s %s", out.Bad("✖"), i, track.Name(task), before, out.Muted("· total "+short(task.Total(c.Now, nil))+" · tmr undo brings it back")))
		return nil
	}
	if c.S("start") == "" && c.S("end") == "" {
		c.Print(fmt.Sprintf("Session %d of %s: %s", i, track.Name(task), before),
			out.Muted(fmt.Sprintf("  Change it: tmr edit %s %d --start 9:00 --end 12:30   (or --delete)", task.Ref(), i)))
		return nil
	}
	// Clock times (9:00) mean the session's own day; an end before the start rolls to the next day.
	start := s.Start
	if v := c.S("start"); v != "" {
		if start, err = when.ParseAt(v, c.Now, s.Start, cfg.DateFormat); err != nil {
			return err
		}
	}
	end := s.End
	if v := c.S("end"); v != "" {
		if end, err = when.ParseAt(v, c.Now, start, cfg.DateFormat); err != nil {
			if !reClock.MatchString(strings.TrimSpace(v)) {
				return err
			}
			end = time.Time{} // later the same day is in the future: maybe the next day isn't
		}
		if !end.After(start) && reClock.MatchString(strings.TrimSpace(v)) {
			if end, err = when.ParseAt(v, c.Now, when.AddDays(start, 1), cfg.DateFormat); err != nil {
				return err
			}
		}
		if end.After(c.Now.Add(time.Second)) {
			return fail.New("%q is in the future", v)
		}
	}
	if !end.IsZero() && !end.After(start) {
		return fail.New("The session would end (%s) before it starts (%s)", track.ClockOrDate(end, c.Now, cfg), track.ClockOrDate(start, c.Now, cfg))
	}
	if i > 1 {
		if prev := task.Sessions[i-2]; start.Before(prev.End) {
			return fail.New("It would overlap session %d (%s). Edit or delete that one first.", i-1, sessionText(prev, c))
		}
	}
	if i < len(task.Sessions) {
		if next := task.Sessions[i]; end.IsZero() || end.After(next.Start) {
			return fail.New("It would overlap session %d (%s). Edit or delete that one first.", i+1, sessionText(next, c))
		}
	}
	s.Start = start
	if !end.IsZero() {
		s.End = end
	}
	c.Dirty = true
	c.Print(fmt.Sprintf("%s Session %d of %s: %s → %s %s", out.Good("✔"), i, track.Name(task), out.Muted(ansiStrip(before)), sessionText(*s, c), totalLine()))
	return nil
}

func cmdRename(c *Ctx) error {
	task, err := track.Require(c.DB, c.Args[0])
	if err != nil {
		return err
	}
	to, err := track.TaskKey(strings.Join(c.Args[1:], " "))
	if err != nil {
		return err
	}
	if clash := track.Find(c.DB, to); clash != nil && clash != task {
		return fail.New("A task named %q already exists", clash.Key)
	}
	old := task.Key
	task.Key = to
	c.Dirty = true
	c.Print(out.Good("✔") + " Renamed " + out.Muted(old) + " → " + track.Name(task))
	return nil
}

func adjust(c *Ctx, sign int) error {
	verb := "add"
	if sign < 0 {
		verb = "sub"
	}
	if c.B("all") {
		statuses, err := track.ParseStatuses(c.S("status"))
		if err != nil {
			return err
		}
		amount := firstArg(c)
		note := ""
		if len(c.Args) > 1 {
			note = strings.TrimSpace(strings.Join(c.Args[1:], " "))
		}
		return c.Apply(track.AdjustAll(c.DB, c.Now, amount, note, sign, statuses))
	}
	if c.S("status") != "" {
		return fail.New("--status only works together with --all")
	}
	if len(c.Args) < 2 {
		return fail.New("Missing arguments. Use: tmr %s <task> <time> [note], or tmr %s --all <time> [note]", verb, verb)
	}
	return c.Apply(track.Adjust(c.DB, c.Now, c.Args[0], c.Args[1], strings.TrimSpace(strings.Join(c.Args[2:], " ")), sign))
}

func cmdAdd(c *Ctx) error { return adjust(c, 1) }
func cmdSub(c *Ctx) error { return adjust(c, -1) }

// confirm asks a yes/no question on the terminal.
func (c *Ctx) confirm(question string) (bool, error) {
	if !c.StdinTTY {
		return false, fail.New("Refusing to delete without confirmation in a non-interactive shell. Pass --yes.")
	}
	fmt.Fprint(c.Stdout, question)
	line, _ := bufio.NewReader(c.Stdin).ReadString('\n')
	answer := strings.ToLower(strings.TrimSpace(line))
	return answer == "y" || answer == "yes", nil
}

func cmdDelete(c *Ctx) error {
	cfg := c.Cfg()
	pattern := firstArg(c)
	hasRange := c.Range().Any()
	if pattern == "" && !c.B("all") && c.S("status") == "" && !hasRange {
		return fail.New("Say what to delete: a task name/pattern, --status <s>, a range (--today, --last 1h, --since …) or --all")
	}
	var tasks []*model.Task
	// An exact name deletes just that task, even if it's part of other names.
	if exact := track.Find(c.DB, pattern); pattern != "" && !hasRange && c.S("status") == "" && exact != nil {
		tasks = []*model.Task{exact}
	} else {
		if c.B("all") {
			pattern = ""
		}
		f, err := c.Filter(pattern)
		if err != nil {
			return err
		}
		f.ByStart = true
		if tasks, err = track.Select(c.DB, c.Now, f); err != nil {
			return err
		}
	}
	if len(tasks) == 0 {
		return fail.New("No tasks match")
	}
	if !c.B("yes") {
		for i, t := range tasks {
			if i == 8 {
				c.Print(out.Muted(fmt.Sprintf("  … and %d more", len(tasks)-8)))
				break
			}
			started := t.FirstActivity()
			c.Print(fmt.Sprintf("  %s %s %s %s", out.StatusIcon(t.Status()), out.Muted(t.Ref()), t.Key,
				out.Muted(short(t.Total(c.Now, nil))+" · started "+when.Stamp(started, cfg.DateFormat))))
		}
		ok, err := c.confirm(fmt.Sprintf("Delete %s? [y/N] ", pluralize(len(tasks), "task")))
		if err != nil {
			return err
		}
		if !ok {
			c.Print(out.Muted("Nothing deleted."))
			return nil
		}
	}
	for _, t := range tasks {
		c.DB.Remove(t)
	}
	c.Dirty = true
	c.Print(out.Bad("✖") + " Deleted " + pluralize(len(tasks), "task") + " " + out.Muted("· tmr undo brings them back"))
	return nil
}

func steps(c *Ctx) (int, error) {
	n := firstArg(c)
	if n == "" {
		return 1, nil
	}
	v, err := strconv.Atoi(n)
	if err != nil || v < 1 {
		return 0, fail.New("%q is not a number of changes. Use: tmr undo 3", n)
	}
	return v, nil
}

func travel(c *Ctx, direction string) error {
	n, err := steps(c)
	if err != nil {
		return err
	}
	done, err := c.Store.Travel(direction, n)
	if err != nil {
		return err
	}
	db, err := c.Store.Load()
	if err != nil {
		return err
	}
	verb := out.Good("↶") + " Undid"
	if direction == store.Redo {
		verb = out.Good("↷") + " Redid"
	}
	for _, e := range done {
		what := "the last change"
		if e.Command != "" {
			what = out.Bold(e.Command)
		}
		c.Print(verb + " " + what + " " + out.Muted("· made "+when.Stamp(e.Time(), db.Config.DateFormat)))
	}
	next := "tmr redo reverts it"
	if len(done) > 1 {
		next = fmt.Sprintf("tmr redo %d reverts it", len(done))
	}
	if direction == store.Redo {
		next = fmt.Sprintf("%d more to redo", len(c.Store.ReadHistory().Redo))
	}
	c.Print(out.Muted(fmt.Sprintf("  %s now · %s", pluralize(len(db.Tasks), "task"), next)))
	return nil
}

func cmdUndo(c *Ctx) error { return travel(c, store.Undo) }
func cmdRedo(c *Ctx) error { return travel(c, store.Redo) }

func cmdHistory(c *Ctx) error {
	h := c.Store.ReadHistory()
	format := model.Defaults().DateFormat
	if db, err := c.Store.Load(); err == nil {
		format = db.Config.DateFormat
	}
	if c.B("json") {
		type row struct {
			At      string `json:"at"`
			Command string `json:"command"`
		}
		rev := func(es []store.Entry) []row {
			rows := []row{}
			for i := len(es) - 1; i >= 0; i-- {
				rows = append(rows, row{At: store.FormatTime(es[i].Time()), Command: es[i].Command})
			}
			return rows
		}
		_, err := c.Stdout.Write(store.Indent(struct {
			Undo []row `json:"undo"`
			Redo []row `json:"redo"`
		}{rev(h.Undo), rev(h.Redo)}))
		return err
	}
	if len(h.Undo) == 0 && len(h.Redo) == 0 {
		c.Print(out.Muted("No changes yet. Every change you make can be undone with tmr undo."))
		return nil
	}
	tbl := out.Table{Title: "History", Info: out.Muted(fmt.Sprintf("up to %d changes", store.HistorySize)), Columns: []out.Column{
		{Header: "", Align: out.Right}, {Header: "When"}, {Header: "Command", Flex: true},
	}}
	cmd := func(e store.Entry, faint bool) string {
		if e.Command == "" {
			return out.Muted("(unknown)")
		}
		if faint {
			return out.Muted(e.Command)
		}
		return e.Command
	}
	if len(h.Redo) > 0 {
		tbl.Rows = append(tbl.Rows, []string{"", out.Title("Redo"), out.Muted("tmr redo [n]")})
		for i, e := range h.Redo {
			tbl.Rows = append(tbl.Rows, []string{out.Muted(itoa(len(h.Redo) - i)), out.Muted(when.Stamp(e.Time(), format)), cmd(e, true)})
		}
		tbl.Rows = append(tbl.Rows, nil)
	}
	tbl.Rows = append(tbl.Rows, []string{"", out.Title("Undo"), out.Muted("tmr undo [n], newest first")})
	if len(h.Undo) == 0 {
		tbl.Rows = append(tbl.Rows, []string{"", out.Muted("nothing"), ""})
	}
	for i := len(h.Undo) - 1; i >= 0; i-- {
		e := h.Undo[i]
		tbl.Rows = append(tbl.Rows, []string{out.Muted(itoa(len(h.Undo) - i)), out.Muted(when.Stamp(e.Time(), format)), cmd(e, false)})
	}
	c.Print(tbl.Render(c.Term()))
	return nil
}
