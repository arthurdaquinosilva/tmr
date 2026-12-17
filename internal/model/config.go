package model

import "fmt"

// Config is the settings, kept in the data file next to the tasks.
type Config struct {
	Exclusive  bool    // starting a task pauses every other running task
	DateFormat string  // dd/mm, mm/dd or iso
	Rate       float64 // default hourly rate for reports; 0 is off
	Currency   string
	Round      string // round each task's total up in reports, e.g. 15m
	Threshold  string // the hours every task should get, e.g. 8h; "" is off
	WorkHours  string // deadline forecasts count only these hours of each day, e.g. 09:00-18:00
	Parallel   string // tasks worked at once in forecasts: a number, or auto (the timers running now)
	WarnAfter  string // flag a timer running this long without a pause; "" is off
	Color      string // auto, always or never
	Theme      string // the colour theme: dark, light, colorblind or mono; "" is automatic
	Cards      string // bordered or filled
}

// Defaults are the settings of a new data file.
func Defaults() Config {
	return Config{DateFormat: "dd/mm", Currency: "$", Parallel: "auto", WarnAfter: "12h", Color: "auto", Cards: "bordered"}
}

// ConfigKeys are the settings' names, in the order the data file and
// `tmr config --json` list them. New ones go at the end.
var ConfigKeys = []string{"exclusive", "dateFormat", "rate", "currency", "round", "threshold", "workHours",
	"parallel", "warnAfter", "color", "theme", "cards"}

// Get is the value of a setting by name: a bool, a float64 or a string.
func (c Config) Get(key string) any {
	switch key {
	case "exclusive":
		return c.Exclusive
	case "dateFormat":
		return c.DateFormat
	case "rate":
		return c.Rate
	case "currency":
		return c.Currency
	case "round":
		return c.Round
	case "threshold":
		return c.Threshold
	case "workHours":
		return c.WorkHours
	case "parallel":
		return c.Parallel
	case "warnAfter":
		return c.WarnAfter
	case "color":
		return c.Color
	case "theme":
		return c.Theme
	case "cards":
		return c.Cards
	}
	return nil
}

// Set changes a setting by name. It reports false, changing nothing, for an
// unknown name or a value of the wrong type.
func (c *Config) Set(key string, v any) bool {
	switch x := v.(type) {
	case bool:
		if key != "exclusive" {
			return false
		}
		c.Exclusive = x
		return true
	case float64:
		if key != "rate" {
			return false
		}
		c.Rate = x
		return true
	case string:
		p := map[string]*string{"dateFormat": &c.DateFormat, "currency": &c.Currency, "round": &c.Round,
			"threshold": &c.Threshold, "workHours": &c.WorkHours, "parallel": &c.Parallel, "warnAfter": &c.WarnAfter,
			"color": &c.Color, "theme": &c.Theme, "cards": &c.Cards}[key]
		if p == nil {
			return false
		}
		*p = x
		return true
	}
	return false
}

// IsKey reports whether key names a setting.
func IsKey(key string) bool { return Defaults().Get(key) != nil }

// Show is a setting's value as people read it.
func Show(v any) string {
	switch x := v.(type) {
	case float64:
		return fmt.Sprint(x)
	case bool:
		return fmt.Sprint(x)
	case string:
		return x
	}
	return ""
}
