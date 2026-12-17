package when

import (
	"strings"
	"testing"
	"time"
)

const (
	H = time.Hour
	M = time.Minute
)

func mustDur(t *testing.T, s string) time.Duration {
	t.Helper()
	d, err := ParseDuration(s)
	if err != nil {
		t.Fatalf("ParseDuration(%q): %v", s, err)
	}
	return d
}

func TestParseDuration(t *testing.T) {
	for in, want := range map[string]time.Duration{
		"1h2m3s": H + 2*M + 3*time.Second, "1h 30m": 90 * M, "1.5h": 90 * M, "45": 45 * M,
		"1:30": 90 * M, "2d": 48 * H, "1:30:15": 90*M + 15*time.Second, " 2H ": 2 * H,
	} {
		if got := mustDur(t, in); got != want {
			t.Errorf("ParseDuration(%q) = %v, want %v", in, got, want)
		}
	}
	for _, bad := range []string{"", "abc", "1x", "1h banana", "h", "1hx2m", "99999999999999999h"} {
		if _, err := ParseDuration(bad); err == nil {
			t.Errorf("ParseDuration(%q) should fail", bad)
		}
	}
}

func TestFormats(t *testing.T) {
	cases := []struct{ got, want string }{
		{Duration(36*M + 8*time.Second), "00h 36m 08s"},
		{Duration(125 * H), "125h 00m 00s"},
		{Compact(H + 2*M), "1h 02m"},
		{Compact(8 * time.Second), "8s"},
		{Compact(36*M + 8*time.Second), "36m 08s"},
		{Clock(H + 2*M + 3*time.Second), "01:02:03"},
		{HM(2*H + 30*M), "2:30"},
		{Span(50 * H), "2d 02h"},
		{Span(3*H + 20*M), "3h 20m"},
		{Span(30 * time.Second), "<1m"},
		{Span(0), "0m"},
		{Ago(5 * M), "5m ago"},
		{Ago(10 * time.Second), "just now"},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("got %q, want %q", c.got, c.want)
		}
	}
	d := time.Date(2026, 12, 4, 9, 5, 0, 0, time.Local)
	for f, want := range map[string]string{DayMonth: "04/12", MonthDay: "12/04", ISO: "12-04"} {
		if got := Date(d, f, false); got != want {
			t.Errorf("Date(%s) = %q, want %q", f, got, want)
		}
	}
	if got := Date(d, ISO, true); got != "2026-12-04" {
		t.Errorf("Date iso with year = %q", got)
	}
}

func local(y int, m time.Month, d, h, min int) time.Time {
	return time.Date(y, m, d, h, min, 0, 0, time.Local)
}

func TestParseAt(t *testing.T) {
	now := local(2026, 11, 21, 15, 0)
	d := func(day, h, m int) time.Time { return local(2026, 11, day, h, m) }
	cases := []struct {
		in     string
		base   time.Time
		format string
		want   time.Time
	}{
		{"10:30", time.Time{}, DayMonth, d(21, 10, 30)},
		{"16:00", time.Time{}, DayMonth, d(20, 16, 0)}, // still ahead today: yesterday's
		{"yesterday 18:00", time.Time{}, DayMonth, d(20, 18, 0)},
		{"Today 9:05", time.Time{}, DayMonth, d(21, 9, 5)},
		{"19/11 08:15", time.Time{}, DayMonth, d(19, 8, 15)},
		{"11/19 08:15", time.Time{}, MonthDay, d(19, 8, 15)},
		{"15m", time.Time{}, DayMonth, now.Add(-15 * M)},
		{"2026-11-20 09:00", time.Time{}, DayMonth, d(20, 9, 0)},
		{"2026-11-20T09:00", time.Time{}, DayMonth, d(20, 9, 0)},
		{"09:00", d(18, 12, 0), DayMonth, d(18, 9, 0)}, // on the base's day
	}
	for _, c := range cases {
		got, err := ParseAt(c.in, now, c.base, c.format)
		if err != nil || !got.Equal(c.want) {
			t.Errorf("ParseAt(%q) = %v, %v; want %v", c.in, got, err, c.want)
		}
	}
	z, err := ParseAt("2026-11-20T12:00:00Z", now, time.Time{}, DayMonth)
	if err != nil || !z.Equal(time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)) {
		t.Errorf("ParseAt with a zone = %v, %v", z, err)
	}
	for in, msg := range map[string]string{"today 16:00": "future", "25:00": "Invalid time", "soon": "Invalid time", "31/02 10:00": "Invalid time"} {
		if _, err := ParseAt(in, now, time.Time{}, DayMonth); err == nil || !strings.Contains(err.Error(), msg) {
			t.Errorf("ParseAt(%q) error = %v, want %q", in, err, msg)
		}
	}
	if _, err := ParseAt("16:00", now, now, DayMonth); err == nil || !strings.Contains(err.Error(), "future") {
		t.Errorf("ParseAt with a base today should refuse the future, got %v", err)
	}
}

func TestParseDay(t *testing.T) {
	now := local(2026, 11, 21, 15, 0) // a Saturday
	cases := map[string]time.Time{
		"today": local(2026, 11, 21, 0, 0), "week": local(2026, 11, 16, 0, 0), "month": local(2026, 11, 1, 0, 0),
		"21/11": local(2026, 11, 21, 0, 0), "3d": local(2026, 11, 18, 0, 0), "2026-11-01": local(2026, 11, 1, 0, 0),
	}
	for in, want := range cases {
		if got, err := ParseDay(in, now, DayMonth); err != nil || !got.Equal(want) {
			t.Errorf("ParseDay(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	if got, _ := ParseDay("11/21", now, MonthDay); !got.Equal(local(2026, 11, 21, 0, 0)) {
		t.Errorf("ParseDay mm/dd = %v", got)
	}
	if _, err := ParseDay("someday", now, DayMonth); err == nil {
		t.Error("ParseDay should refuse garbage")
	}
}

func TestRoundUp(t *testing.T) {
	if RoundUp(16*M, 15*M) != 30*M || RoundUp(15*M, 15*M) != 15*M || RoundUp(7, 0) != 7 {
		t.Error("RoundUp")
	}
}

func TestParseDue(t *testing.T) {
	now := local(2026, 12, 4, 15, 0) // Friday 15:00
	d := func(m time.Month, day, h, min int) time.Time { return local(2026, m, day, h, min) }
	cases := []struct {
		in, format string
		want       time.Time
	}{
		{"18:00", DayMonth, d(12, 4, 18, 0)},
		{"10:00", DayMonth, d(12, 5, 10, 0)},
		{"tomorrow", DayMonth, d(12, 5, 23, 59)},
		{"tomorrow 9:30", DayMonth, d(12, 5, 9, 30)},
		{"fri", DayMonth, d(12, 4, 23, 59)},
		{"fri 10:00", DayMonth, d(12, 11, 10, 0)},
		{"monday 9:00", DayMonth, d(12, 7, 9, 0)},
		{"05/12 18:00", DayMonth, d(12, 5, 18, 0)},
		{"12/05 18:00", MonthDay, d(12, 5, 18, 0)},
		{"2026-12-05 18:00", DayMonth, d(12, 5, 18, 0)},
		{"2026-12-05T18:00", DayMonth, d(12, 5, 18, 0)},
		{"05/01", DayMonth, local(2027, 1, 5, 23, 59)},
		{"3h", DayMonth, now.Add(3 * H)},
		{"in 2d", DayMonth, now.Add(48 * H)},
		{"+90m", DayMonth, now.Add(90 * M)},
	}
	for _, c := range cases {
		got, err := ParseDue(c.in, now, c.format)
		if err != nil || !got.Equal(c.want) {
			t.Errorf("ParseDue(%q) = %v, %v; want %v", c.in, got, err, c.want)
		}
	}
	for _, bad := range []string{"", "soon", "25:00", "45", "31/02x", "31/02"} {
		if _, err := ParseDue(bad, now, DayMonth); err == nil {
			t.Errorf("ParseDue(%q) should fail", bad)
		}
	}
}

func TestWorkTime(t *testing.T) {
	from := local(2026, 12, 4, 15, 0)
	if got := WorkTime(from, from.Add(72*H), ""); got != 72*H {
		t.Errorf("all day: %v", got)
	}
	if got := WorkTime(from, from.Add(72*H), "09:00-18:00"); got != 27*H {
		t.Errorf("work hours: %v", got) // Fri 15-18, Sat, Sun, Mon 9-15
	}
	if got := WorkTime(from, from.Add(H), "09:00-18:00"); got != H {
		t.Errorf("one hour: %v", got)
	}
	if got := WorkTime(from.Add(H), from, "09:00-18:00"); got != 0 {
		t.Errorf("backwards: %v", got)
	}
	for _, bad := range []string{"18:00-09:00", "9-18", "09:00-24:30", "09:60-10:00"} {
		if _, _, err := ParseWorkHours(bad); err == nil {
			t.Errorf("ParseWorkHours(%q) should fail", bad)
		}
	}
}

// Daylight-saving changes, in a time zone that has them. New York in 2026:
// clocks go forward on 8 March (a 23h day) and back on 1 November (a 25h day).
func TestDST(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skip("no time zone database:", err)
	}
	l := func(m time.Month, d, h, min int) time.Time { return time.Date(2026, m, d, h, min, 0, 0, ny) }
	if l(11, 2, 0, 0).Sub(l(11, 1, 0, 0)) != 25*H || l(3, 9, 0, 0).Sub(l(3, 8, 0, 0)) != 23*H {
		t.Fatal("the zone should have DST")
	}
	eq := func(name string, got, want time.Time) {
		t.Helper()
		if !got.Equal(want) {
			t.Errorf("%s = %v, want %v", name, got, want)
		}
	}
	eq("addDays +1 on the 25h day", AddDays(l(11, 1, 12, 0), 1), l(11, 2, 0, 0))
	eq("addDays -1 after the 25h day", AddDays(l(11, 2, 12, 0), -1), l(11, 1, 0, 0))
	eq("addDays +1 on the 23h day", AddDays(l(3, 8, 12, 0), 1), l(3, 9, 0, 0))
	eq("addDays -1 after the 23h day", AddDays(l(3, 9, 0, 30), -1), l(3, 8, 0, 0))
	eq("addDays +7 over the change", AddDays(l(10, 30, 0, 0), 7), l(11, 6, 0, 0))
	day := func(in string, now time.Time) time.Time {
		v, err := ParseDay(in, now, DayMonth)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	eq("yesterday after the 25h day", day("yesterday", l(11, 2, 10, 0)), l(11, 1, 0, 0))
	eq("yesterday after the 23h day", day("yesterday", l(3, 9, 0, 30)), l(3, 8, 0, 0))
	eq("7d", day("7d", l(11, 4, 10, 0)), l(10, 28, 0, 0))
	eq("week in November", day("week", l(11, 4, 10, 0)), l(11, 2, 0, 0))
	eq("week in March", day("week", l(3, 11, 10, 0)), l(3, 9, 0, 0))
	due := func(in string, now time.Time) time.Time {
		v, err := ParseDue(in, now, DayMonth)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	eq("tomorrow 9:00 over the change", due("tomorrow 9:00", l(10, 31, 20, 0)), l(11, 1, 9, 0))
	eq("tomorrow on the 23h day", due("tomorrow", l(3, 7, 20, 0)), l(3, 8, 23, 59))
	eq("mon 18:00 over the change", due("mon 18:00", l(10, 30, 12, 0)), l(11, 2, 18, 0))
	eq("8:00 already gone", due("8:00", l(3, 7, 22, 0)), l(3, 8, 8, 0))
	if got := WorkTime(l(10, 31, 0, 0), l(11, 3, 0, 0), "09:00-17:00"); got != 24*H {
		t.Errorf("work hours over the 25h day: %v", got)
	}
	if got := WorkTime(l(3, 7, 0, 0), l(3, 10, 0, 0), "09:00-17:00"); got != 24*H {
		t.Errorf("work hours over the 23h day: %v", got)
	}
	if got := WorkTime(l(11, 1, 0, 0), l(11, 2, 0, 0), ""); got != 25*H {
		t.Errorf("the 25h day: %v", got)
	}
	eq("startOfDay on the 25h day", StartOfDay(l(11, 1, 23, 30)), l(11, 1, 0, 0))
}

func FuzzParse(f *testing.F) {
	for _, s := range []string{"1h30m", "45", "1:30", "10:30", "yesterday 18:00", "04/12 18:00", "2026-11-21 10:30",
		"2026-11-21T10:30:00+0300", "fri 18:00", "in 2d", "+90m", "09:00-18:00", "7d", "week"} {
		f.Add(s)
	}
	now := local(2026, 12, 4, 15, 0)
	f.Fuzz(func(t *testing.T, s string) {
		_, _ = ParseDuration(s)
		_, _ = ParseAt(s, now, time.Time{}, DayMonth)
		_, _ = ParseAt(s, now, now, MonthDay)
		_, _ = ParseDue(s, now, DayMonth)
		_, _, _ = ParseBound(s, now, ISO)
		_, _ = ParseDay(s, now, DayMonth)
		_, _, _ = ParseWorkHours(s)
	})
}
