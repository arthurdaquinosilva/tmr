package track

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/arthurdaquinosilva/tmr/internal/fail"
	"github.com/arthurdaquinosilva/tmr/internal/model"
	"github.com/arthurdaquinosilva/tmr/internal/out"
	"github.com/arthurdaquinosilva/tmr/internal/when"
)

// Result is what an action did: lines for stdout, notes for stderr (hints
// and warnings), and whether the data changed and must be saved.
type Result struct {
	Out, Err []string
	Changed  bool
}

func (r *Result) say(format string, args ...any) { r.Out = append(r.Out, fmt.Sprintf(format, args...)) }
func (r *Result) note(format string, args ...any) {
	r.Err = append(r.Err, fmt.Sprintf(format, args...))
}

// Last is the result's last line, for a one-line toast in tmr ui.
func (r Result) Last() string {
	if len(r.Out) == 0 {
		return ""
	}
	return r.Out[len(r.Out)-1]
}

// Forgotten are the running tasks whose current session has gone on longer
// than warnAfter: probably left on by mistake. Longest first.
func Forgotten(db *model.DB, now time.Time) []*model.Task {
	if db.Config.WarnAfter == "" {
		return nil
	}
	limit, err := when.ParseDuration(db.Config.WarnAfter)
	if err != nil || limit <= 0 {
		return nil
	}
	var out []*model.Task
	for _, t := range db.ByStatus(model.Running) {
		if t.Open().Dur(now, nil) >= limit {
			out = append(out, t)
		}
	}
	slices.SortStableFunc(out, func(a, b *model.Task) int { return cmp.Compare(b.Open().Dur(now, nil), a.Open().Dur(now, nil)) })
	return out
}

// ForgottenLine is "⚠ api has been running 14h 02m, since 04/12 09:00. Forgot
// to pause? tmr pause t1 --at <when you stopped>".
func ForgottenLine(t *model.Task, now time.Time, cfg model.Config) string {
	s := t.Open()
	return out.Warn(fmt.Sprintf("⚠ %s has been running %s, since %s.", t.Key, when.Span(s.Dur(now, nil)), when.Stamp(s.Start, cfg.DateFormat))) +
		out.Muted(" Forgot to pause? tmr pause "+t.Ref()+" --at <when you stopped>")
}

// Resolve is the moment an action happens: --at read against now, or now.
func Resolve(at string, now time.Time, cfg model.Config) (time.Time, error) {
	if at == "" {
		return now, nil
	}
	return when.ParseAt(at, now, time.Time{}, cfg.DateFormat)
}

func atSuffix(given bool, at, now time.Time, cfg model.Config) string {
	if !given {
		return ""
	}
	return out.Muted(" at " + ClockOrDate(at, now, cfg))
}

// StartOpts are start's options.
type StartOpts struct {
	At        string
	Exclusive bool   // pause every other running task first
	Due       string // set a deadline too
	Target    string // set a target too
}

// pauseOthers pauses every running task but except, at at.
func pauseOthers(db *model.DB, except *model.Task, at, now time.Time, r *Result) {
	for _, other := range db.ByStatus(model.Running) {
		if other == except {
			continue
		}
		stop := at
		if s := other.Open(); stop.Before(s.Start) {
			stop = s.Start
		}
		if _, err := other.Pause(stop, now); err != nil {
			continue
		}
		r.Changed = true
		r.say("%s %s %s %s", out.StatusIcon(model.Paused), out.Warn("Paused  "), Name(other), out.Muted("· total "+when.Compact(other.Total(now, nil))))
	}
}

// ApplyPlan sets a deadline and a target given with new or start.
func ApplyPlan(t *model.Task, due, target string, now time.Time, cfg model.Config) error {
	if due != "" {
		d, err := when.ParseDue(due, now, cfg.DateFormat)
		if err != nil {
			return err
		}
		t.Due = d
	}
	if target != "" {
		d, err := ParseTarget(target)
		if err != nil {
			return err
		}
		t.Estimate = d
	}
	return nil
}

// PlanLine is "  Forecast: 9h 00m missing · 20h 00m left · ✔ fits", or "".
func PlanLine(db *model.DB, t *model.Task, now time.Time) string {
	f := Plan(db, now)[t]
	if f == nil {
		return ""
	}
	return "  " + out.Muted("Forecast:") + " " + Summary(f)
}

// Start starts the task named by the first word, creating it if needed; the
// other words are its description, and +words its tags.
func Start(db *model.DB, now time.Time, words []string, o StartOpts) (Result, error) {
	var r Result
	if len(words) == 0 {
		return r, fail.New("Missing arguments: give a task name, or use --all to start every paused and idle task.\n\nUsage: tmr start <task> [description...]  |  tmr start --all")
	}
	err := startOne(db, now, words, o, &r)
	return r, err
}

func startOne(db *model.DB, now time.Time, words []string, o StartOpts, r *Result) error {
	cfg := db.Config
	task := Find(db, words[0])
	key := ""
	if task != nil {
		key = task.Key
	} else {
		k, err := TaskKey(words[0])
		if err != nil {
			return err
		}
		key = k
	}
	tags, desc, err := SplitTags(words[1:])
	if err != nil {
		return err
	}
	at, err := Resolve(o.At, now, cfg)
	if err != nil {
		return err
	}

	if task != nil && task.Status() == model.Running {
		if o.Exclusive {
			pauseOthers(db, task, at, now, r)
		}
		if desc != "" {
			task.Description = desc
		}
		added := task.AddTags(tags)
		if err := ApplyPlan(task, o.Due, o.Target, now, cfg); err != nil {
			return err
		}
		r.Changed = r.Changed || desc != "" || len(added) > 0 || o.Due != "" || o.Target != ""
		r.say("%s %s is already running %s", out.StatusIcon(model.Running), Name(task),
			out.Muted(fmt.Sprintf("· session %s · total %s", when.Compact(task.Open().Dur(now, nil)), when.Compact(task.Total(now, nil)))))
		return nil
	}
	// Check everything that can fail before changing anything.
	if o.Due != "" {
		if _, err := when.ParseDue(o.Due, now, cfg.DateFormat); err != nil {
			return err
		}
	}
	if o.Target != "" {
		if _, err := ParseTarget(o.Target); err != nil {
			return err
		}
	}
	if task != nil {
		if s := task.Open(); s == nil && len(task.Sessions) > 0 {
			last := task.Sessions[len(task.Sessions)-1].End
			if at.Before(last) {
				return fail.New("Can't start before the previous session ended (%s)", when.Time(last))
			}
		}
	}
	if at.After(now.Add(time.Second)) {
		return fail.New("That time is in the future")
	}
	if o.Exclusive || cfg.Exclusive {
		pauseOthers(db, task, at, now, r)
	}
	created := task == nil
	if created {
		close := Similar(key, Keys(db), 1)
		task = db.Add(model.NewTask(key, at))
		if len(close) > 0 {
			other := Find(db, close[0])
			r.note("%s", out.Muted(fmt.Sprintf("  New task %q. Meant %s (%s)? Undo with: tmr undo, then tmr start %s", key, other.Key, other.Ref(), other.Ref())))
		}
	}
	before, err := task.Start(at, now)
	if err != nil {
		return err
	}
	if desc != "" {
		task.Description = desc
	}
	task.AddTags(tags)
	_ = ApplyPlan(task, o.Due, o.Target, now, cfg)

	verb, extra := "Started ", ""
	switch {
	case created || before == model.Idle:
	case before == model.Finished:
		verb = "Reopened"
		extra = out.Muted(" · total so far " + when.Compact(task.Total(now, nil)))
	default:
		verb = "Resumed "
		extra = out.Muted(" · total so far " + when.Compact(task.Total(now, nil)))
	}
	tagText := ""
	if len(tags) > 0 {
		tagText = " " + Tags(task, false)
	}
	r.say("%s %s %s%s%s%s", out.StatusIcon(model.Running), out.Good(verb), Name(task), tagText, atSuffix(o.At != "", at, now, cfg), extra)
	if o.Due != "" || o.Target != "" {
		if l := PlanLine(db, task, now); l != "" {
			r.say("%s", l)
		}
	}
	r.Changed = true
	for _, f := range Forgotten(db, now) {
		if f != task {
			r.note("  %s", ForgottenLine(f, now, cfg))
		}
	}
	return nil
}

// StartAll starts every paused and idle task; finished ones stay finished.
func StartAll(db *model.DB, now time.Time, at string) (Result, error) {
	var r Result
	targets := db.ByStatus(model.Paused, model.Idle)
	slices.SortStableFunc(targets, func(a, b *model.Task) int { return strings.Compare(a.Key, b.Key) })
	if len(targets) == 0 {
		return r, fail.New("Nothing to start: every task is already running or finished")
	}
	if db.Config.Exclusive && len(targets)+len(db.ByStatus(model.Running)) > 1 {
		return r, fail.New("Exclusive mode is on, so only one task can run at a time. Start one: tmr start <task>\n  (or turn it off: tmr config exclusive false)")
	}
	for _, t := range targets {
		if err := startOne(db, now, []string{t.Key}, StartOpts{At: at}, &r); err != nil {
			return r, err
		}
	}
	return r, nil
}

// Create makes an idle task, started later with tmr start.
func Create(db *model.DB, now time.Time, words []string, due, target string) (Result, error) {
	var r Result
	if existing := Find(db, words[0]); existing != nil {
		return r, fail.New("%q already exists (%s). Start it with: tmr start %q", existing.Key, existing.Status(), existing.Key)
	}
	key, err := TaskKey(words[0])
	if err != nil {
		return r, err
	}
	tags, desc, err := SplitTags(words[1:])
	if err != nil {
		return r, err
	}
	task := model.NewTask(key, now)
	task.Description = desc
	task.AddTags(tags)
	if err := ApplyPlan(task, due, target, now, db.Config); err != nil { // before adding: a bad --due leaves nothing
		return r, err
	}
	db.Add(task)
	extra := ""
	if len(task.Tags) > 0 {
		extra += " " + Tags(task, false)
	}
	if desc != "" {
		extra += out.Muted(" · " + desc)
	}
	r.say("%s %s %s%s %s", out.StatusIcon(model.Idle), out.Good("Created "), Name(task), extra, out.Muted(fmt.Sprintf("· start it with: tmr start %q", key)))
	if !task.Due.IsZero() || task.Estimate > 0 {
		if l := PlanLine(db, task, now); l != "" {
			r.say("%s", l)
		}
	}
	r.Changed = true
	return r, nil
}

// Pause pauses a task, or with no key every running one.
func Pause(db *model.DB, now time.Time, key, at string) (Result, error) {
	var r Result
	when_, err := Resolve(at, now, db.Config)
	if err != nil {
		return r, err
	}
	var targets []*model.Task
	if key != "" {
		t, err := Require(db, key)
		if err != nil {
			return r, err
		}
		targets = []*model.Task{t}
	} else if targets = db.ByStatus(model.Running); len(targets) == 0 {
		return r, fail.New("Nothing is running")
	}
	for _, t := range targets {
		s, err := t.Pause(when_, now)
		if err != nil {
			return r, err
		}
		r.say("%s %s %s%s %s", out.StatusIcon(model.Paused), out.Warn("Paused  "), Name(t), atSuffix(at != "", when_, now, db.Config),
			out.Muted(fmt.Sprintf("· session %s · total %s", when.Compact(s.Dur(now, nil)), when.Compact(t.Total(now, nil)))))
	}
	r.Changed = true
	return r, nil
}

// Resume resumes a task; with no key, the one paused last.
func Resume(db *model.DB, now time.Time, key, at string) (Result, error) {
	var task *model.Task
	if key != "" {
		t, err := Require(db, key)
		if err != nil {
			return Result{}, err
		}
		if t.Status() == model.Running {
			return Result{}, fail.New("%q is already running", t.Key)
		}
		task = t
	} else {
		paused := db.ByStatus(model.Paused)
		if len(paused) == 0 {
			return Result{}, fail.New("No paused task to resume")
		}
		slices.SortStableFunc(paused, func(a, b *model.Task) int { return b.LastActivity(now).Compare(a.LastActivity(now)) })
		task = paused[0]
	}
	var r Result
	err := startOne(db, now, []string{task.Key}, StartOpts{At: at}, &r)
	return r, err
}

// ResumeAll resumes every task paused together in the last pause.
func ResumeAll(db *model.DB, now time.Time, at string) (Result, error) {
	var r Result
	paused := db.ByStatus(model.Paused)
	if len(paused) == 0 {
		return r, fail.New("No paused task to resume")
	}
	ended := func(t *model.Task) time.Time { return t.Sessions[len(t.Sessions)-1].End }
	last := ended(paused[0])
	for _, t := range paused {
		if ended(t).After(last) {
			last = ended(t)
		}
	}
	var group []*model.Task
	for _, t := range paused {
		if last.Sub(ended(t)) < time.Second {
			group = append(group, t)
		}
	}
	slices.SortStableFunc(group, func(a, b *model.Task) int { return strings.Compare(a.Key, b.Key) })
	if len(group) > 1 && db.Config.Exclusive {
		return r, fail.New("Exclusive mode is on, so only one task can run at a time. Resume one: tmr up <task>\n  (or turn it off: tmr config exclusive false)")
	}
	for _, t := range group {
		if err := startOne(db, now, []string{t.Key}, StartOpts{At: at}, &r); err != nil {
			return r, err
		}
	}
	return r, nil
}

// Finish marks a task finished (no key: the one running); further words
// replace its description.
func Finish(db *model.DB, now time.Time, words []string, at string) (Result, error) {
	var r Result
	var task *model.Task
	var err error
	if len(words) > 0 {
		task, err = Require(db, words[0])
	} else {
		task, err = ImplicitRunning(db, "finish")
	}
	if err != nil {
		return r, err
	}
	moment, err := Resolve(at, now, db.Config)
	if err != nil {
		return r, err
	}
	if err := task.Finish(moment, now); err != nil {
		return r, err
	}
	if len(words) > 1 {
		if d := strings.TrimSpace(strings.Join(words[1:], " ")); d != "" {
			task.Description = d
		}
	}
	r.say("%s %s %s%s %s", out.StatusIcon(model.Finished), out.Done("Finished"), Name(task), atSuffix(at != "", moment, now, db.Config),
		out.Muted("· total "+when.Compact(task.Total(now, nil))))
	r.Changed = true
	return r, nil
}

// Cancel throws away the running session of a task (no key: the one running);
// a task left with nothing at all is removed.
func Cancel(db *model.DB, now time.Time, key string) (Result, error) {
	var r Result
	var task *model.Task
	var err error
	if key != "" {
		task, err = Require(db, key)
	} else {
		task, err = ImplicitRunning(db, "cancel")
	}
	if err != nil {
		return r, err
	}
	s, err := task.Cancel()
	if err != nil {
		return r, err
	}
	removed := len(task.Sessions) == 0 && len(task.Adjustments) == 0 && task.Description == ""
	if removed {
		db.Remove(task)
	}
	msg := fmt.Sprintf("%s Discarded the running session of %s %s", out.Bad("✖"), Name(task),
		out.Muted(fmt.Sprintf("(%s since %s)", when.Compact(s.Dur(now, nil)), when.Time(s.Start))))
	if removed {
		msg += out.Muted(" · task removed, it had no other time")
	}
	r.say("%s", msg)
	r.Changed = true
	return r, nil
}

// Adjust adds (sign 1) or subtracts (sign -1) time on a task; adding to a
// task that doesn't exist creates it.
func Adjust(db *model.DB, now time.Time, key, amount, note string, sign int) (Result, error) {
	var r Result
	d, err := when.ParseDuration(amount)
	if err != nil {
		return r, err
	}
	if d == 0 {
		return r, fail.New("Duration must be greater than zero")
	}
	task := Find(db, key)
	if task == nil {
		if sign < 0 {
			if _, err := Require(db, key); err != nil {
				return r, err
			}
		}
		k, err := TaskKey(key)
		if err != nil {
			return r, err
		}
		task = model.NewTask(k, now)
		if err := task.Adjust(d, note, now); err != nil {
			return r, err
		}
		db.Add(task)
	} else if err := task.Adjust(time.Duration(sign)*d, note, now); err != nil {
		return r, err
	}
	r.say("%s %s %s %s", out.Good("✔"), adjustVerb(d, sign), Name(task), out.Muted("· total "+when.Compact(task.Total(now, nil))))
	r.Changed = true
	return r, nil
}

func adjustVerb(d time.Duration, sign int) string {
	if sign > 0 {
		return out.Good("Added " + when.Compact(d) + " to")
	}
	return out.Warn("Subtracted " + when.Compact(d) + " from")
}

// AdjustAll adds or subtracts the same time on every unfinished task, or the
// statuses given; all or nothing.
func AdjustAll(db *model.DB, now time.Time, amount, note string, sign int, statuses []string) (Result, error) {
	var r Result
	verb := "add"
	if sign < 0 {
		verb = "sub"
	}
	if amount == "" {
		return r, fail.New("Missing time. Use: tmr %s --all <time> [note]", verb)
	}
	d, err := when.ParseDuration(amount)
	if err != nil {
		return r, fail.New("%q is not a time. With --all, don't name a task: tmr %s --all <time> [note]", amount, verb)
	}
	if d == 0 {
		return r, fail.New("Duration must be greater than zero")
	}
	targets, err := Unfinished(db, statuses)
	if err != nil {
		return r, err
	}
	var short []string
	for _, t := range targets {
		if have := t.Total(now, nil); have+time.Duration(sign)*d < 0 {
			short = append(short, fmt.Sprintf("%s (%s) has %s", t.Key, t.Ref(), when.Compact(have)))
		}
	}
	if len(short) > 0 {
		return r, fail.New("Can't subtract %s: %s. Nothing was changed.", when.Compact(d), strings.Join(short, ", "))
	}
	for _, t := range targets {
		_ = t.Adjust(time.Duration(sign)*d, note, now)
		r.say("%s %s %s %s", out.Good("✔"), adjustVerb(d, sign), Name(t), out.Muted("· total "+when.Compact(t.Total(now, nil))))
	}
	r.say("%s", out.Muted(Count(len(targets), "task")+" changed · tmr undo reverts all of them"))
	r.Changed = true
	return r, nil
}

// Unfinished lists the tasks with the statuses given, or every unfinished
// task, by id.
func Unfinished(db *model.DB, statuses []string) ([]*model.Task, error) {
	given := statuses != nil
	if !given {
		statuses = []string{model.Running, model.Paused, model.Idle}
	}
	targets := db.ByStatus(statuses...)
	slices.SortStableFunc(targets, func(a, b *model.Task) int { return a.ID - b.ID })
	if len(targets) == 0 {
		if given {
			return nil, fail.New("No %s tasks", strings.Join(statuses, "/"))
		}
		return nil, fail.New("No unfinished tasks. To include finished ones: -s finished")
	}
	return targets, nil
}
