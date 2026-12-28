package main

import (
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"testing"
	"time"
)

// Months with the same background must look the same, whatever is behind them,
// and custom colors must be used exactly as chosen.
func TestSameColorsInAllMonths(t *testing.T) {
	photo := image.NewRGBA(image.Rect(0, 0, 1920, 1080))
	draw.Draw(photo, image.Rect(0, 0, 1920, 600), image.White, image.Point{}, draw.Src)
	draw.Draw(photo, image.Rect(0, 600, 1920, 1080), image.Black, image.Point{}, draw.Src)
	k := defaultCalendar()
	k.setStyle(0, true, monthStyle{120, 120, 120, 40})
	areas := func() (a []area) {
		months, err := renderMonths(1920, 1080, time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC), k)
		if err != nil {
			t.Fatal(err)
		}
		for _, g := range months {
			a = append(a, area{g.r, g.look})
		}
		return
	}
	if d := darkTextStyles(photo, areas()); len(areas()) != 3 || len(d) != 1 {
		t.Error("different automatic colors:", d)
	}
	k.setStyle(1, false, monthStyle{0, 0, 0, 90})
	if d := darkTextStyles(photo, areas()); len(d) != 2 || d[monthStyle{0, 0, 0, 90}] {
		t.Error(d)
	}

	k.TextColor, k.SundayColor, k.HolidayColor = &rgb{1, 2, 3}, &rgb{4, 5, 6}, &rgb{7, 8, 9}
	k.OutlineMode, k.OutlineColor, k.OutlineStrength = outlineCustom, &rgb{10, 11, 12}, 50
	if k.textColors(true) != k.textColors(false) {
		t.Error("custom colors depend on the background")
	}
	c, width := k.outline(color.NRGBA{255, 255, 255, 255}, monthStyle{0, 0, 0, 10}, false)
	c2, width2 := k.outline(color.NRGBA{0, 0, 0, 255}, monthStyle{255, 255, 255, 90}, true)
	if c != c2 || width != width2 || c != (color.NRGBA{10, 11, 12, 255}) {
		t.Error("custom outline changes:", c, c2, width, width2)
	}
}

func TestWeekStart(t *testing.T) {
	for text, want := range map[string]time.Weekday{`{}`: time.Monday, `{"SundayFirst":true}`: time.Sunday, `{"SundayFirst":false}`: time.Monday, `{"WeekStart":6}`: time.Saturday, `{"WeekStart":0}`: time.Sunday} {
		k := defaultCalendar()
		if err := json.Unmarshal([]byte(text), &k); err != nil || k.normalized().WeekStart != want {
			t.Error(text, k.WeekStart, err)
		}
	}
	if n := weekNumber(time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)); n != 1 { // Saturday to January 1
		t.Error(n)
	}
}
