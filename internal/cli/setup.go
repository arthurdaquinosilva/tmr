package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/arthurdaquinosilva/tmr/internal/fail"
	"github.com/arthurdaquinosilva/tmr/internal/model"
	"github.com/arthurdaquinosilva/tmr/internal/out"
	"github.com/arthurdaquinosilva/tmr/internal/store"
	"github.com/arthurdaquinosilva/tmr/internal/track"
	"github.com/arthurdaquinosilva/tmr/internal/when"
	"github.com/arthurdaquinosilva/tuikit/style"
)

func ansiStrip(s string) string { return ansi.Strip(s) }

// configHelp explains each setting, in the order tmr config lists them.
var configHelp = []struct{ key, kind, desc string }{
	{"exclusive", "true|false", "Starting a task pauses every other running task"},
	{"dateFormat", "dd/mm|mm/dd|iso", "How dates are shown and parsed"},
	{"rate", "number", "Default hourly rate for reports (0 = off)"},
	{"currency", "text", "Currency symbol for amounts"},
	{"round", "duration", "Round each task up in reports, e.g. 15m (empty = off)"},
	{"warnAfter", "duration", "Flag a timer that has run this long without a pause (forgotten?), e.g. 12h (empty = off)"},
	{"threshold", "duration", "Hours each task should get: Missing column, deadline forecasts, ⚑ once reached, e.g. 8h (empty = off)"},
	{"workHours", "HH:MM-HH:MM", "Deadline forecasts only count these hours of each day, e.g. 09:00-18:00 (empty = all day)"},
	{"parallel", "auto|number", "Tasks you work on at once, for deadline forecasts; auto = the timers running now (1 = one after another)"},
	{"color", "auto|always|never", "Colored output"},
	{"theme", "dark|light|colorblind|mono", "Colour theme of tmr ui and printed output (empty = dark, or mono under NO_COLOR)"},
	{"cards", "bordered|filled", "Cards: a border, or a background barely off the terminal's"},
}

var reBool = regexp.MustCompile(`(?i)^(true|false|yes|no|on|off|1|0)$`)

// coerce checks a setting's new value and gives it its type.
func coerce(key, value string) (any, error) {
	switch key {
	case "exclusive":
		if !reBool.MatchString(value) {
			return nil, fail.New("exclusive must be true or false")
		}
		return slices.Contains([]string{"true", "yes", "on", "1"}, strings.ToLower(value)), nil
	case "dateFormat":
		if !slices.Contains([]string{when.DayMonth, when.MonthDay, when.ISO}, value) {
			return nil, fail.New("dateFormat must be dd/mm, mm/dd or iso")
		}
	case "rate":
		n, err := strconv.ParseFloat(value, 64)
		if err != nil || n < 0 || n != n {
			return nil, fail.New("rate must be a positive number")
		}
		return n, nil
	case "round":
		if value != "" {
			if _, err := when.ParseDuration(value); err != nil {
				return nil, err
			}
		}
	case "warnAfter", "threshold":
		if value == "" {
			return "", nil
		}
		d, err := when.ParseDuration(value)
		if err != nil {
			return nil, err
		}
		if d <= 0 { // "0" turns it off
			return "", nil
		}
	case "workHours":
		if value == "" {
			return "", nil
		}
		start, end, err := when.ParseWorkHours(value)
		if err != nil {
			return nil, err
		}
		return fmt.Sprintf("%02d:%02d-%02d:%02d", start/60, start%60, end/60, end%60), nil
	case "parallel":
		v := strings.ToLower(strings.TrimSpace(value))
		if v == "auto" {
			return v, nil
		}
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 99 {
			return nil, fail.New("parallel must be auto or a whole number from 1 to 99")
		}
		return strconv.Itoa(n), nil
	case "color":
		if !slices.Contains([]string{"auto", "always", "never"}, value) {
			return nil, fail.New("color must be auto, always or never")
		}
	case "theme":
		if value != "" && !slices.Contains(style.Names(), value) {
			return nil, fail.New("theme must be one of %s (or empty for the default)", strings.Join(style.Names(), ", "))
		}
	case "cards":
		if !slices.Contains(style.CardStyles(), value) {
			return nil, fail.New("cards must be %s", strings.Join(style.CardStyles(), " or "))
		}
	}
	return value, nil
}

func cmdConfig(c *Ctx) error {
	cfg := &c.DB.Config
	key := firstArg(c)
	if key != "" && !model.IsKey(key) {
		return fail.New("Unknown setting %q. Available: %s", key, strings.Join(model.ConfigKeys, ", "))
	}
	if c.B("json") {
		if key != "" {
			return fail.New("--json shows every setting; leave out the key")
		}
		var b strings.Builder
		b.WriteString("{")
		for _, k := range model.ConfigKeys {
			fmt.Fprintf(&b, "%s:%s,", store.Marshal(k), store.Marshal(cfg.Get(k)))
		}
		fmt.Fprintf(&b, `"dataFile":%s}`, store.Marshal(c.Store.DBPath()))
		var v json.RawMessage = []byte(b.String())
		_, err := c.Stdout.Write(store.Indent(v))
		return err
	}
	def := model.Defaults()
	if key == "" {
		var rows [][]string
		for _, h := range configHelp {
			v := cfg.Get(h.key)
			shown := model.Show(v)
			if shown == "" {
				shown = out.Muted("(off)")
				if h.key == "theme" {
					shown = out.Muted("(auto)")
				}
			}
			if v != def.Get(h.key) {
				shown += out.Key(" *")
			}
			rows = append(rows, []string{out.Bold(h.key), shown, out.Muted(h.desc)})
		}
		tbl := out.Table{Title: "Settings", Info: out.Muted("* changed"), Rows: rows, Columns: []out.Column{
			{Header: "Setting"}, {Header: "Value"}, {Header: "What it does", Flex: true, Max: 70},
		}, Footer: [][2]string{{out.Muted("Data file: " + c.Store.DBPath()), ""}}}
		c.Print(tbl.Render(c.Term()))
		return nil
	}
	if c.B("unset") {
		cfg.Set(key, def.Get(key))
		c.Dirty = true
		c.Print(out.Good("✔") + " " + key + " reset to " + string(store.Marshal(def.Get(key))))
		return nil
	}
	if len(c.Args) < 2 {
		c.Print(model.Show(cfg.Get(key)))
		return nil
	}
	v, err := coerce(key, c.Args[1])
	if err != nil {
		return err
	}
	cfg.Set(key, v)
	c.Dirty = true
	c.Print(out.Good("✔") + " " + key + " = " + string(store.Marshal(v)))
	return nil
}

// cmdImport copies tasks from the time-tracker-cli package (the timer command).
func cmdImport(c *Ctx) error {
	file := firstArg(c)
	if file == "" {
		home, _ := os.UserHomeDir()
		file = filepath.Join(home, ".config", "configstore", "time-tracker-cli.json")
	}
	data, err := os.ReadFile(file)
	if err != nil {
		reason := err.Error()
		if os.IsNotExist(err) {
			reason = "file not found"
		}
		return fail.New("Could not read %s: %s", file, reason)
	}
	var old struct {
		Tasks map[string]struct {
			Description string `json:"description"`
			Status      string `json:"status"`
			Start       any    `json:"start"`
			Stop        any    `json:"stop"`
			Timings     []struct {
				Start any `json:"start"`
				Stop  any `json:"stop"`
			} `json:"timings"`
		} `json:"tasks"`
	}
	if err := json.Unmarshal(data, &old); err != nil {
		return fail.New("Could not read %s: %v", file, err)
	}
	moment := func(v any) (time.Time, bool) {
		switch x := v.(type) {
		case float64:
			return time.UnixMilli(int64(x)), true
		case string:
			return store.ParseTime(x)
		}
		return time.Time{}, false
	}
	keys := make([]string, 0, len(old.Tasks))
	for k := range old.Tasks {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	imported, skipped := 0, 0
	dry := c.B("dry-run")
	for _, key := range keys {
		ot := old.Tasks[key]
		if existing := track.Find(c.DB, key); existing != nil {
			if !c.B("force") {
				skipped++
				c.Note(out.Warn("!") + " Skipped \"" + key + "\" (already exists, use --force to overwrite)")
				continue
			}
			if !dry {
				c.DB.Remove(existing)
			}
		}
		timings := ot.Timings
		if timings == nil && ot.Start != nil {
			timings = append(timings, struct {
				Start any `json:"start"`
				Stop  any `json:"stop"`
			}{ot.Start, ot.Stop})
		}
		task := model.NewTask(key, c.Now)
		task.Description = ot.Description
		for _, tm := range timings {
			start, ok := moment(tm.Start)
			if !ok {
				continue
			}
			end, _ := moment(tm.Stop)
			task.Sessions = append(task.Sessions, model.Session{Start: start, End: end})
		}
		for i := range task.Sessions { // only the last session may be open
			if task.Sessions[i].End.IsZero() && i < len(task.Sessions)-1 {
				task.Sessions[i].End = task.Sessions[i+1].Start
			}
		}
		if len(task.Sessions) > 0 {
			task.CreatedAt = task.Sessions[0].Start
			if last := task.Sessions[len(task.Sessions)-1]; ot.Status == "FINISHED" && !last.End.IsZero() {
				task.FinishedAt = last.End
			}
		}
		if !dry {
			c.DB.Add(task)
		}
		imported++
		c.Print("  " + out.Pad(out.StatusBadge(task.Status()), 10, out.Left) + "  " + out.Pad(key, 24, out.Left) + " " + when.Duration(task.Total(c.Now, nil)))
	}
	verb := "Imported"
	if dry {
		verb = "Would import"
	}
	extra := ""
	if skipped > 0 {
		extra = out.Muted(fmt.Sprintf(" · %d skipped", skipped))
	}
	c.Print(out.Good("✔") + " " + verb + " " + pluralize(imported, "task") + extra + out.Muted(" from "+file))
	if !dry && imported > 0 {
		c.Dirty = true
	}
	return nil
}
