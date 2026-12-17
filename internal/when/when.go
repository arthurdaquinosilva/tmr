// Package when parses and formats the durations, dates and moments people type
// and read in tmr: "1h30m", "yesterday 18:00", "fri 18:00", "00h 36m 08s".
//
// Every calculation is in the location of the times it is given (time.Local
// in tmr), counting calendar days rather than 24-hour blocks, so a day with a
// daylight-saving change, 23 or 25 hours long, still starts at midnight.
package when

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/arthurdaquinosilva/tmr/internal/fail"
)

// Date formats, as the dateFormat setting names them.
const (
	DayMonth = "dd/mm"
	MonthDay = "mm/dd"
	ISO      = "iso"
)

// maxDuration is the longest duration tmr accepts: a century. Anything longer
// is a typo, and would overflow time.Duration's arithmetic.
const maxDuration = 100 * 365 * 24 * time.Hour

var (
	reNumber   = regexp.MustCompile(`^\d+(\.\d+)?$`)
	reClockDur = regexp.MustCompile(`^(\d+):(\d{2})(?::(\d{2}))?$`)
	reUnits    = regexp.MustCompile(`(\d+(?:\.\d+)?)([dhms])`)
	reSpaces   = regexp.MustCompile(`\s+`)
)

var units = map[string]float64{"d": 86_400_000, "h": 3_600_000, "m": 60_000, "s": 1_000}

// ParseDuration reads a human duration: "1h2m3s", "1h 30m", "90m", "1.5h",
// "45" (a bare number is minutes), "1:30" (h:mm) or "1:30:15".
func ParseDuration(input string) (time.Duration, error) {
	s := reSpaces.ReplaceAllString(strings.ToLower(strings.TrimSpace(input)), "")
	if s == "" {
		return 0, fail.New("Empty duration")
	}
	bad := fail.New("Invalid duration %q. Examples: 1h30m, 45m, 1.5h, 2h5m10s", input)
	var ms float64
	switch {
	case reNumber.MatchString(s):
		n, _ := strconv.ParseFloat(s, 64)
		ms = n * units["m"]
	case reClockDur.MatchString(s):
		m := reClockDur.FindStringSubmatch(s)
		h, _ := strconv.ParseFloat(m[1], 64)
		mi, _ := strconv.ParseFloat(m[2], 64)
		sec := 0.0
		if m[3] != "" {
			sec, _ = strconv.ParseFloat(m[3], 64)
		}
		ms = (h*3600 + mi*60 + sec) * 1000
	default:
		consumed := 0
		for _, m := range reUnits.FindAllStringSubmatchIndex(s, -1) {
			if m[0] != consumed { // something between two parts: "1h x 2m"
				return 0, bad
			}
			n, _ := strconv.ParseFloat(s[m[2]:m[3]], 64)
			ms += n * units[s[m[4]:m[5]]]
			consumed = m[1]
		}
		if consumed == 0 || consumed != len(s) {
			return 0, bad
		}
	}
	if math.IsNaN(ms) || math.IsInf(ms, 0) || ms > float64(maxDuration/time.Millisecond) {
		return 0, fail.New("Duration %q is too long", input)
	}
	return time.Duration(math.Round(ms)) * time.Millisecond, nil
}

func pad2(n int) string {
	if n < 10 && n >= 0 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

// hms splits a duration into whole hours, minutes and seconds, rounding down.
func hms(d time.Duration) (h, m, s int) {
	sec := int64(d / time.Second)
	if sec < 0 {
		sec = -sec
	}
	return int(sec / 3600), int(sec % 3600 / 60), int(sec % 60)
}

// Duration is the classic, aligned form: "00h 36m 08s", "125h 00m 00s".
func Duration(d time.Duration) string {
	h, m, s := hms(d)
	sign := ""
	if d < 0 {
		sign = "-"
	}
	return fmt.Sprintf("%s%sh %sm %ss", sign, pad2(h), pad2(m), pad2(s))
}

// Compact is the short form for messages: "1h 02m", "36m 08s", "8s".
func Compact(d time.Duration) string {
	h, m, s := hms(d)
	sign := ""
	if d < 0 {
		sign = "-"
	}
	switch {
	case h > 0:
		return fmt.Sprintf("%s%dh %sm", sign, h, pad2(m))
	case m > 0:
		return fmt.Sprintf("%s%dm %ss", sign, m, pad2(s))
	}
	return fmt.Sprintf("%s%ds", sign, s)
}

// Clock is the stopwatch form: "01:02:03".
func Clock(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	h, m, s := hms(d)
	return pad2(h) + ":" + pad2(m) + ":" + pad2(s)
}

// HM is hours and minutes, the usual timesheet cell: "2:30".
func HM(d time.Duration) string {
	min := int64(d / time.Minute)
	return fmt.Sprintf("%d:%s", min/60, pad2(int(min%60)))
}

// Span is a compact span for countdowns: "2d 04h", "3h 20m", "45m", "<1m".
func Span(d time.Duration) string {
	if d < 0 {
		d = -d
	}
	min := int64(d / time.Minute)
	days, h, m := min/1440, min%1440/60, min%60
	switch {
	case min == 0 && d != 0:
		return "<1m"
	case days > 0:
		return fmt.Sprintf("%dd %sh", days, pad2(int(h)))
	case h > 0:
		return fmt.Sprintf("%dh %sm", h, pad2(int(m)))
	}
	return fmt.Sprintf("%dm", m)
}

// Ago says how long ago something was: "just now", "5m ago", "2h ago", "3d ago".
func Ago(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", d/time.Minute)
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", d/time.Hour)
	}
	return fmt.Sprintf("%dd ago", d/(24*time.Hour))
}

// Time is the time of day: "09:05".
func Time(t time.Time) string { return t.Format("15:04") }

// Date is the day in the user's format: "04/12", "12/04" or "12-04"; with the
// year, "04/12/2026", "12/04/2026" or "2026-12-04".
func Date(t time.Time, format string, year bool) string {
	dd, mm, yyyy := pad2(t.Day()), pad2(int(t.Month())), strconv.Itoa(t.Year())
	switch format {
	case ISO:
		if year {
			return yyyy + "-" + mm + "-" + dd
		}
		return mm + "-" + dd
	case MonthDay:
		if year {
			return mm + "/" + dd + "/" + yyyy
		}
		return mm + "/" + dd
	}
	if year {
		return dd + "/" + mm + "/" + yyyy
	}
	return dd + "/" + mm
}

// Stamp is a moment with its date: "04/12 09:05".
func Stamp(t time.Time, format string) string { return Date(t, format, false) + " " + Time(t) }

// StartOfDay is local midnight on t's day.
func StartOfDay(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

// AddDays is midnight n calendar days after (or before) t's day. Days are not
// always 24 hours long: on a daylight-saving change one is 23 or 25.
func AddDays(t time.Time, n int) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d+n, 0, 0, 0, 0, t.Location())
}

// at is h:m on t's day.
func at(t time.Time, h, m int) time.Time {
	y, mo, d := t.Date()
	return time.Date(y, mo, d, h, m, 0, 0, t.Location())
}

func atoi(s string) int { n, _ := strconv.Atoi(s); return n }

var (
	reISODate = regexp.MustCompile(`^(\d{4})-(\d{1,2})-(\d{1,2})$`)
	reSlashed = regexp.MustCompile(`^(\d{1,2})/(\d{1,2})(?:/(\d{4}))?$`)
)

// calendarDate reads "2026-11-21", or "21/11" and "21/11/2026" (month first
// with mm/dd), as midnight in now's location; a date without a year is in
// now's year.
func calendarDate(s string, now time.Time, format string) (time.Time, bool) {
	var y, m, d int
	if g := reISODate.FindStringSubmatch(s); g != nil {
		y, m, d = atoi(g[1]), atoi(g[2]), atoi(g[3])
	} else if g := reSlashed.FindStringSubmatch(s); g != nil {
		d, m = atoi(g[1]), atoi(g[2])
		if format == MonthDay {
			d, m = m, d
		}
		y = now.Year()
		if g[3] != "" {
			y = atoi(g[3])
		}
	} else {
		return time.Time{}, false
	}
	t := time.Date(y, time.Month(m), d, 0, 0, 0, 0, now.Location())
	if t.Day() != d || int(t.Month()) != m { // 31/02, 00/13
		return time.Time{}, false
	}
	return t, true
}

var reDaysAgo = regexp.MustCompile(`^(\d+)d$`)

// ParseDay reads the start of a day-ish range boundary, for --since and
// --until: today, yesterday, week (its Monday), month, 7d, 2026-11-01, 21/11.
func ParseDay(input string, now time.Time, format string) (time.Time, error) {
	s := strings.ToLower(strings.TrimSpace(input))
	today := StartOfDay(now)
	switch s {
	case "today":
		return today, nil
	case "yesterday":
		return AddDays(today, -1), nil
	case "week":
		dow := (int(today.Weekday()) + 6) % 7 // Monday = 0
		return AddDays(today, -dow), nil
	case "month":
		return time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, today.Location()), nil
	}
	if g := reDaysAgo.FindStringSubmatch(s); g != nil && len(g[1]) <= 6 {
		return AddDays(today, -atoi(g[1])), nil
	}
	if t, ok := calendarDate(s, now, format); ok {
		return t, nil
	}
	return time.Time{}, fail.New("Invalid date %q. Use today, yesterday, week, month, 7d, 2026-11-01 or 21/11", input)
}

var (
	reHM       = regexp.MustCompile(`^(\d{1,2}):(\d{2})$`)
	reDateTime = regexp.MustCompile(`^(\d{4})-(\d{1,2})-(\d{1,2})[ t](\d{1,2}):(\d{2})$`)
	reAgoish   = regexp.MustCompile(`^[\d.hms]+$`)
)

// ParseBound reads one end of a --since/--until range. Day-ish inputs (today,
// month, 7d, 21/11…) cover the whole day, and exact is false; times are exact:
// "10:30" (today), "2026-11-21 10:30", "2h" or "30m" (that long ago).
func ParseBound(input string, now time.Time, format string) (t time.Time, exact bool, err error) {
	s := strings.ToLower(strings.TrimSpace(input))
	if g := reHM.FindStringSubmatch(s); g != nil {
		h, m := atoi(g[1]), atoi(g[2])
		if h > 23 || m > 59 {
			return t, false, fail.New("Invalid time %q", input)
		}
		return at(now, h, m), true, nil
	}
	if g := reDateTime.FindStringSubmatch(s); g != nil {
		day, ok := calendarDate(g[1]+"-"+g[2]+"-"+g[3], now, format)
		h, m := atoi(g[4]), atoi(g[5])
		if !ok || h > 23 || m > 59 {
			return t, false, fail.New("Invalid date %q", input)
		}
		return at(day, h, m), true, nil
	}
	// "2h", "30m", "1h30m" ago; "7d" stays day-ish: from the start of that day.
	if strings.ContainsAny(s, "hms") && reAgoish.MatchString(s) {
		d, err := ParseDuration(s)
		if err != nil {
			return t, false, err
		}
		return now.Add(-d), true, nil
	}
	t, err = ParseDay(s, now, format)
	return t, false, err
}

var (
	reRelDay   = regexp.MustCompile(`^(today|yesterday) (\d{1,2}):(\d{2})$`)
	reDayTime  = regexp.MustCompile(`^(\d{1,2}/\d{1,2}(?:/\d{4})?) (\d{1,2}):(\d{2})$`)
	reISOStart = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}[ t]\d{1,2}:\d{2}`)
	reISOFull  = regexp.MustCompile(`^(\d{4})-(\d{2})-(\d{2})[ t](\d{1,2}):(\d{2})(?::(\d{2})(?:\.\d+)?)?(z|[+-]\d{2}:?\d{2})?$`)
)

// ParseAt reads a moment in the past, for --at and session edits:
//
//	10:30                 the most recent 10:30 (yesterday's if today's is still
//	                      ahead), or 10:30 on base's day when base is not zero
//	yesterday 18:00, today 9:00, 04/12 18:00, "2026-11-21 10:30"
//	15m, 1h30m            that long ago
func ParseAt(input string, now, base time.Time, format string) (time.Time, error) {
	s := reSpaces.ReplaceAllString(strings.ToLower(strings.TrimSpace(input)), " ")
	bad := fail.New(`Invalid time %q. Use 10:30, "yesterday 18:00", "04/12 18:00", 15m (= 15 minutes ago) or "2026-11-21 10:30"`, input)
	clock := func(day time.Time, hs, ms string) (time.Time, error) {
		h, m := atoi(hs), atoi(ms)
		if h > 23 || m > 59 {
			return time.Time{}, bad
		}
		return at(day, h, m), nil
	}
	var t time.Time
	var err error
	switch {
	case reHM.MatchString(s):
		g := reHM.FindStringSubmatch(s)
		day := now
		if !base.IsZero() {
			day = base
		}
		if t, err = clock(day, g[1], g[2]); err != nil {
			return t, err
		}
		if base.IsZero() && t.After(now.Add(time.Second)) {
			t, _ = clock(AddDays(now, -1), g[1], g[2])
		}
	case reRelDay.MatchString(s):
		g := reRelDay.FindStringSubmatch(s)
		day := now
		if g[1] == "yesterday" {
			day = AddDays(now, -1)
		}
		if t, err = clock(day, g[2], g[3]); err != nil {
			return t, err
		}
	case reDayTime.MatchString(s):
		g := reDayTime.FindStringSubmatch(s)
		day, ok := calendarDate(g[1], now, format)
		if !ok {
			return t, bad
		}
		if t, err = clock(day, g[2], g[3]); err != nil {
			return t, err
		}
	case reISOStart.MatchString(s):
		g := reISOFull.FindStringSubmatch(s)
		if g == nil {
			return t, bad
		}
		day, ok := calendarDate(g[1]+"-"+g[2]+"-"+g[3], now, format)
		if !ok {
			return t, bad
		}
		if t, err = clock(day, g[4], g[5]); err != nil {
			return t, err
		}
		if g[6] != "" {
			t = t.Add(time.Duration(atoi(g[6])) * time.Second)
		}
		if g[7] != "" { // an explicit zone: Z, +03:00 or +0300
			sec, zone := g[6], strings.ToUpper(g[7])
			if sec == "" {
				sec = "00"
			}
			if zone != "Z" && !strings.Contains(zone, ":") {
				zone = zone[:3] + ":" + zone[3:]
			}
			iso := fmt.Sprintf("%s-%s-%sT%s:%s:%s%s", g[1], g[2], g[3], pad2(atoi(g[4])), g[5], sec, zone)
			p, perr := time.Parse(time.RFC3339, iso)
			if perr != nil {
				return t, bad
			}
			t = p.In(now.Location())
		}
	default:
		d, derr := ParseDuration(s)
		if derr != nil {
			return t, bad
		}
		t = now.Add(-d)
	}
	if t.After(now.Add(time.Second)) {
		return t, fail.New("%q is in the future", input)
	}
	return t, nil
}

// RoundUp rounds d up to a whole number of units; a zero unit leaves it alone.
func RoundUp(d, unit time.Duration) time.Duration {
	if unit <= 0 {
		return d
	}
	return time.Duration(math.Ceil(float64(d)/float64(unit))) * unit
}

var weekdays = []string{"sunday", "monday", "tuesday", "wednesday", "thursday", "friday", "saturday"}

var (
	reDueRel   = regexp.MustCompile(`^(?:in |\+)?\s*((?:\d+(?:\.\d+)?[dhms] ?)+)$`)
	reDueParts = regexp.MustCompile(`^(.*?)(?:[ t]?(\d{1,2}):(\d{2}))?$`)
	reYear     = regexp.MustCompile(`\d{4}`)
)

// ParseDue reads a deadline, a moment usually ahead. A day without a time
// means the end of that day (23:59).
//
//	"18:00"                    today at 18:00 (tomorrow if that already passed)
//	"tomorrow", "fri 18:00"    the next such day, at its end or the time given
//	"05/12", "05/12 18:00", "2026-12-05 18:00"   a date (this year, or next if gone)
//	"3h", "in 2d", "+90m"      that long from now
func ParseDue(input string, now time.Time, format string) (time.Time, error) {
	raw := strings.TrimSpace(input)
	s := reSpaces.ReplaceAllString(strings.ToLower(raw), " ")
	bad := fail.New(`Invalid deadline %q. Use 18:00, tomorrow, "fri 18:00", "05/12 18:00", "2026-12-05 18:00" or 3h / 2d (from now)`, raw)
	if s == "" {
		return time.Time{}, bad
	}
	if g := reDueRel.FindStringSubmatch(s); g != nil {
		d, err := ParseDuration(g[1])
		if err != nil {
			return time.Time{}, err
		}
		return now.Add(d), nil
	}
	g := reDueParts.FindStringSubmatch(s)
	if g == nil {
		return time.Time{}, bad
	}
	day, hasTime := strings.TrimSpace(g[1]), g[2] != ""
	h, m := 23, 59
	if hasTime {
		h, m = atoi(g[2]), atoi(g[3])
		if h > 23 || m > 59 {
			return time.Time{}, bad
		}
	}
	on := func(d time.Time) time.Time { return at(d, h, m) }

	switch {
	case day == "":
		if !hasTime {
			return time.Time{}, bad
		}
		if t := on(now); t.After(now) {
			return t, nil
		}
		return on(AddDays(now, 1)), nil
	case day == "today":
		return on(now), nil
	case day == "tomorrow":
		return on(AddDays(now, 1)), nil
	}
	if len(day) >= 3 {
		for wd, name := range weekdays {
			if strings.HasPrefix(name, day) {
				ahead := (wd - int(now.Weekday()) + 7) % 7
				t := on(AddDays(now, ahead))
				if !t.After(now) {
					t = on(AddDays(now, 7))
				}
				return t, nil
			}
		}
	}
	cal, ok := calendarDate(day, now, format)
	if !ok {
		return time.Time{}, bad
	}
	t := on(cal)
	// "05/01" typed in December means next January.
	if !reYear.MatchString(day) && t.Before(StartOfDay(now)) {
		t = on(time.Date(cal.Year()+1, cal.Month(), cal.Day(), 0, 0, 0, 0, cal.Location()))
	}
	return t, nil
}

var reWorkHours = regexp.MustCompile(`^(\d{1,2}):(\d{2})\s*-\s*(\d{1,2}):(\d{2})$`)

// ParseWorkHours reads "09:00-18:00" as minutes after midnight.
func ParseWorkHours(spec string) (start, end int, err error) {
	g := reWorkHours.FindStringSubmatch(strings.TrimSpace(spec))
	if g != nil {
		start, end = atoi(g[1])*60+atoi(g[2]), atoi(g[3])*60+atoi(g[4])
		if atoi(g[2]) <= 59 && atoi(g[4]) <= 59 && end <= 24*60 && start < end {
			return start, end, nil
		}
	}
	return 0, 0, fail.New("Invalid work hours %q. Use a range within one day, like 09:00-18:00", spec)
}

// WorkTime is the working time between two moments: all of it, or with a spec
// like "09:00-18:00" only those hours of each day.
func WorkTime(from, to time.Time, spec string) time.Duration {
	if !to.After(from) {
		return 0
	}
	if spec == "" {
		return to.Sub(from)
	}
	start, end, err := ParseWorkHours(spec)
	if err != nil {
		return to.Sub(from)
	}
	var total time.Duration
	for day := StartOfDay(from); day.Before(to); day = AddDays(day, 1) {
		y, m, d := day.Date()
		a := time.Date(y, m, d, 0, start, 0, 0, day.Location())
		b := time.Date(y, m, d, 0, end, 0, 0, day.Location())
		lo, hi := a, b
		if from.After(lo) {
			lo = from
		}
		if to.Before(hi) {
			hi = to
		}
		if hi.After(lo) {
			total += hi.Sub(lo)
		}
	}
	return total
}
