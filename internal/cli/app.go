package cli

import (
	"os"
	"slices"
	"strings"

	"github.com/arthurdaquinosilva/tmr/internal/fail"
	"github.com/arthurdaquinosilva/tmr/internal/model"
	"github.com/arthurdaquinosilva/tmr/internal/store"
	"github.com/arthurdaquinosilva/tmr/internal/track"
	"github.com/arthurdaquinosilva/tmr/internal/ui"
	"github.com/arthurdaquinosilva/tuikit/style"
)

// uiTarget is what tmr ui opens on.
type uiTarget struct {
	tab    string // one of ui.TabNames
	all    bool   // Now: idle and finished tasks too
	filter track.Filter
	byTag  bool
	task   int // open this task's details (0 is none)
}

func cmdUI(c *Ctx) error {
	tab := strings.ToLower(c.S("tab"))
	if tab != "" && !slices.Contains(ui.TabNames, tab) {
		return fail.New("Unknown --tab %q. Use: %s", tab, strings.Join(ui.TabNames, ", "))
	}
	return openUI(c, uiTarget{tab: tab})
}

// openUI runs the full-screen app.
func openUI(c *Ctx, t uiTarget) error {
	theme, cards := c.S("theme"), c.S("cards")
	if theme != "" {
		if !slices.Contains(style.Names(), theme) {
			return fail.New("Unknown theme %q. Use: %s", theme, strings.Join(style.Names(), ", "))
		}
	}
	if cards != "" && !slices.Contains(style.CardStyles(), cards) {
		return fail.New("Unknown card style %q. Use: %s", cards, strings.Join(style.CardStyles(), ", "))
	}
	if !c.StdinTTY || !c.StdoutTTY {
		return fail.New("The live view needs a terminal. Print once instead: leave out --watch, or use tmr status")
	}
	if theme != "" {
		if err := style.Configure(theme); err != nil {
			return err
		}
	}
	if cards != "" {
		if err := style.SetCards(cards); err != nil {
			return err
		}
	}
	o := ui.Options{Version: c.Version, Store: c.Store, Now: c.Env.Now, Tab: t.tab, All: t.all, Pattern: t.filter.Pattern,
		Statuses: t.filter.Statuses, Sort: t.filter.Sort, Range: c.Range(), ByTag: t.byTag, Task: t.task, Demo: c.B("demo")}
	if o.Demo {
		dir, err := os.MkdirTemp("", "tmr-demo-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		o.Store = store.Store{Dir: dir}
		if err := o.Store.Save(ui.DemoDB(c.Env.Now()), ""); err != nil {
			return err
		}
	}
	env := *c.Env
	env.Store = o.Store
	o.Do = Doer(env)
	return ui.Run(o, c.Store.Dir)
}

// Doer runs commands for the app as Run would, but for the colours, which the
// app has set, and returns what they print instead of printing it.
func Doer(env Env) func(args ...string) (string, string, error) {
	return func(args ...string) (string, string, error) {
		var stdout, stderr strings.Builder
		e := env
		e.Stdout, e.Stderr, e.StdinTTY = &stdout, &stderr, false
		e.Columns = func() int { return 0 }
		err := run(args, e, func(string, model.Config) {})
		return stdout.String(), stderr.String(), err
	}
}
