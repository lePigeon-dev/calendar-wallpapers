package main

import (
	"testing"
	"time"
)

func TestHolidays(t *testing.T) {
	day := func(s string) time.Time { d, _ := time.Parse("2006-01-02", s); return d }
	for _, c := range []struct {
		country, date string
		want          bool
	}{{"PL", "2026-12-24", true}, {"PL", "2026-12-26", true}, {"PL", "2027-03-29", true}, {"PL", "2026-12-28", false},
		{"US", "2026-07-04", true}, {"DE", "2026-10-03", true}, {"PL", "2040-01-06", true}, {"PL", "2060-01-06", false}} {
		if isHoliday(c.country, day(c.date)) != c.want {
			t.Error(c)
		}
	}
}

func TestCountries(t *testing.T) {
	defer func(l, r string) { language, systemRegion = l, r }(language, systemRegion)
	find := func(text string) (codes string) {
		for _, c := range countryList() {
			if c.matches(text) {
				codes += c.code + " "
			}
		}
		return
	}
	for _, l := range languages {
		language = l.code
		if n := names(); len(n.Months) != 12 || len(n.Short) != 12 || len(n.Days) != 7 {
			t.Error(l.code, "month or day names missing")
		}
		for _, c := range countryList() {
			if c.name == "" {
				t.Error(l.code, "no name of", c.code)
			}
		}
		if c := automaticCountry(); loadCalendarData().Holidays[c] == nil {
			t.Error(l.code, "no holidays of", c)
		}
	}
	language, systemRegion = "pl", "DE"
	if c := automaticCountry(); c != "PL" {
		t.Error(c)
	}
	language = "en"
	systemRegion = "GB"
	if c := automaticCountry(); c != "GB" {
		t.Error(c)
	}
	language = "pl"
	for text, want := range map[string]string{"slow": "SK SI ", "WŁOCH": "IT ", "germany": "DE ", "polska": "PL "} {
		if got := find(text); got != want {
			t.Errorf("%s: %s", text, got)
		}
	}
}

func TestWeekNumbers(t *testing.T) {
	d := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	if n := weekNumber(d, false); n != 53 {
		t.Error(n)
	}
	if n := weekNumber(d.AddDate(0, 0, -1), true); n != 1 { // the week with January 1, 2027
		t.Error(n)
	}
	if n := weekNumber(time.Date(2027, 1, 3, 12, 0, 0, 0, time.UTC), true); n != 2 {
		t.Error(n)
	}
}

// The default look must not change its size, because saved positions depend on it.
func TestMetrics(t *testing.T) {
	k := defaultCalendar()
	if m := k.metrics(); m.width != 304 || m.height < 245 || m.height > 247 {
		t.Error(m)
	}
	for _, scale := range []int{minTextScale, maxTextScale} {
		for _, frames := range []string{framesNone, framesSquare, framesRounded, framesCircle, framesGrid} {
			k.TextScale, k.DayFrames, k.WeekNumbers, k.Today = scale, frames, true, todayBackground
			if g, err := renderMonths(1920, 1080, time.Now(), k); err != nil || len(g) == 0 {
				t.Error(scale, frames, len(g), err)
			}
		}
	}
}
