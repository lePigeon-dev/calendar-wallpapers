package main

import (
	"encoding/json"
	"image/color"
	"math"
	"sort"
	"time"
)

// Sizes are for scale 1, a 1080p screen.
const (
	calMargin          = 20.0
	calGap             = 12.0
	calTaskbar         = 52.0 // room for the taskbar
	maxMonths          = 60
	layoutStacked      = "stacked"
	layoutSide         = "side"
	layoutCustom       = "custom"
	defaultScale       = 100
	minScale, maxScale = 50, 200
)

const minTextScale, maxTextScale = 50, 200

const (
	outlineAuto   = ""
	outlineCustom = "custom"
	outlineNone   = "none"

	todayNone       = ""
	todayBold       = "bold"
	todayBackground = "background"
)

// Shapes around the day numbers.
const (
	framesNone    = ""
	framesSquare  = "square"
	framesRounded = "rounded"
	framesCircle  = "circle"
	framesGrid    = "grid"
)

// calendar describes which months to show and where.
type calendar struct {
	MonthsBack, MonthsAhead int
	Mode                    string
	Scale                   int        // percent
	Positions               []position // only for the custom layout
	WeekStart               time.Weekday
	DayFrames               string // shape around the day numbers; empty = none
	Font                    string // key of fontFamilies; empty = default
	TextScale               int    // percent
	TextColor, SundayColor  *rgb   // nil = chosen automatically
	OutlineMode             string // outlineAuto, outlineCustom or outlineNone
	OutlineColor            *rgb   // for outlineCustom
	OutlineStrength         int    // percent
	Holidays                bool   // mark official holidays
	Country                 string // two-letter code; empty = automatic
	HolidayColor            *rgb   // nil = red
	Today                   string // todayNone, todayBold or todayBackground
	TodayColor              *rgb   // nil = automatic
	WeekNumbers             bool
	Shared                  *monthStyle        // background of months without their own style
	Styles                  map[int]monthStyle // background per month; 0 = current, -1 = previous and so on
}

// monthStyle is a background color and its opacity in percent.
type monthStyle struct {
	R, G, B uint8
	Opacity int
}

func (k calendar) monthStyle(offset int) monthStyle {
	if s, found := k.Styles[offset]; found {
		return s
	}
	if k.Shared != nil {
		return *k.Shared
	}
	return monthStyle{16, 20, 28, 75}
}

// UnmarshalJSON also reads settings of versions before 1.8.
func (k *calendar) UnmarshalJSON(b []byte) error {
	type plain calendar
	var old struct{ SundayFirst bool }
	if err := json.Unmarshal(b, (*plain)(k)); err != nil {
		return err
	}
	if _ = json.Unmarshal(b, &old); old.SundayFirst {
		k.WeekStart = time.Sunday
	}
	return nil
}

func (k calendar) clone() calendar {
	k.Positions = append([]position{}, k.Positions...)
	if k.Shared != nil {
		w := *k.Shared
		k.Shared = &w
	}
	look := map[int]monthStyle{}
	for m, s := range k.Styles {
		look[m] = s
	}
	k.Styles = look
	return k
}

// setStyle changes the background of one month, or of all of them.
func (k *calendar) setStyle(offset int, all bool, s monthStyle) {
	s.Opacity = min(max(s.Opacity, 0), 100)
	if all {
		k.Shared, k.Styles = &s, nil
		return
	}
	if k.Styles == nil {
		k.Styles = map[int]monthStyle{}
	}
	k.Styles[offset] = s
}

// rgb is a custom text color.
type rgb struct{ R, G, B uint8 }

// position of a month in the grid. Columns are counted from the right edge, so
// that calendars stay in their corner when the resolution changes.
type position struct{ Offset, Column, Row int }

func defaultCalendar() calendar {
	return calendar{MonthsBack: 1, MonthsAhead: 1, Mode: layoutStacked, WeekStart: time.Monday, Scale: defaultScale, Font: defaultFont, TextScale: 100, OutlineStrength: 50, Holidays: true}
}

func (k calendar) normalized() calendar {
	k.MonthsBack = min(max(k.MonthsBack, 0), maxMonths)
	k.MonthsAhead = min(max(k.MonthsAhead, 0), maxMonths)
	if k.Scale == 0 {
		k.Scale = defaultScale
	}
	k.Scale = min(max(k.Scale, minScale), maxScale)
	if k.Mode != layoutSide && k.Mode != layoutCustom {
		k.Mode = layoutStacked
	}
	if k.TextScale == 0 {
		k.TextScale = 100
	}
	k.TextScale = min(max(k.TextScale, minTextScale), maxTextScale)
	k.OutlineStrength = min(max(k.OutlineStrength, 10), 100)
	if k.OutlineMode != outlineCustom && k.OutlineMode != outlineNone {
		k.OutlineMode = outlineAuto
	}
	if k.OutlineMode == outlineCustom && k.OutlineColor == nil {
		c := contrasting(k.TextColor.or(color.NRGBA{255, 255, 255, 255}))
		k.OutlineColor = &rgb{c.R, c.G, c.B}
	}
	if k.WeekStart < time.Sunday || k.WeekStart > time.Saturday {
		k.WeekStart = time.Monday
	}
	if k.Today != todayBold && k.Today != todayBackground {
		k.Today = todayNone
	}
	if _, found := fontFamilies[k.Font]; !found {
		k.Font = defaultFont
	}
	switch k.DayFrames {
	case framesSquare, framesRounded, framesCircle, framesGrid:
	default:
		k.DayFrames = framesNone
	}
	return k
}

func (k calendar) scaleFor(w, h int) float64 {
	s := math.Min(float64(h)/1080, float64(w)/1100)
	s = math.Max(s, math.Min(0.85, float64(h)/860)) // keep digits readable on small screens
	return s * float64(k.Scale) / 100
}

// grid returns how many columns and rows fit on the screen.
func (k calendar) grid(w, h int) (cols, rows int) {
	m := k.metrics()
	s := k.scaleFor(w, h)
	cols = int((float64(w)/s - 2*calMargin + calGap) / (m.width + calGap))
	rows = int((float64(h)/s - calMargin - calTaskbar + calGap) / (m.height + calGap))
	return max(1, cols), max(1, rows)
}

// arrange places every month. If they do not all fit, the ones closest to the
// current month are kept.
func (k calendar) arrange(w, h int) []position {
	k = k.normalized()
	cols, rows := k.grid(w, h)
	a, b := -k.MonthsBack, k.MonthsAhead
	for b-a+1 > cols*rows {
		if -a > b {
			a++
		} else {
			b--
		}
	}
	n := b - a + 1
	res := make([]position, 0, n)
	if k.Mode == layoutCustom {
		taken := map[[2]int]bool{}
		placed := map[int]bool{}
		for _, p := range k.Positions {
			m := [2]int{p.Column, p.Row}
			if p.Offset < a || p.Offset > b || placed[p.Offset] || taken[m] ||
				p.Column < 0 || p.Column >= cols || p.Row < 0 || p.Row >= rows {
				continue
			}
			placed[p.Offset], taken[m] = true, true
			res = append(res, p)
		}
		for m := a; m <= b; m++ {
			if placed[m] {
				continue
			}
		search:
			for x := 0; x < cols; x++ {
				for y := 0; y < rows; y++ {
					if !taken[[2]int{x, y}] {
						taken[[2]int{x, y}] = true
						res = append(res, position{m, x, y})
						break search
					}
				}
			}
		}
		sort.Slice(res, func(i, j int) bool { return res[i].Offset < res[j].Offset })
		return res
	}
	for i := 0; i < n; i++ {
		p := position{Offset: a + i}
		if k.Mode == layoutStacked {
			p.Column, p.Row = (n-1)/rows-i/rows, i%rows
		} else {
			p.Column, p.Row = min(n, cols)-1-i%cols, i/cols
		}
		res = append(res, p)
	}
	return res
}

// move puts a month in the given cell, swapping places if it is taken.
func (k calendar) move(offset, col, row, w, h int) calendar {
	pos := k.arrange(w, h)
	var oldPos position
	for _, p := range pos {
		if p.Offset == offset {
			oldPos = p
		}
	}
	for i := range pos {
		if pos[i].Offset == offset {
			pos[i].Column, pos[i].Row = col, row
		} else if pos[i].Column == col && pos[i].Row == row {
			pos[i].Column, pos[i].Row = oldPos.Column, oldPos.Row
		}
	}
	k.Mode, k.Positions = layoutCustom, pos
	return k
}
