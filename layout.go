package main

import (
	"math"
	"sort"
)

// Size of one month at scale 1 (1080p screen).
const (
	calWidth, calHeight = 304.0, 246.0
	calMargin           = 20.0
	calGap              = 12.0
	calTaskbar          = 52.0 // room for the taskbar
	maxMonths           = 60
	layoutStacked       = "stacked"
	layoutSide          = "side"
	layoutCustom        = "custom"
	defaultScale        = 100
	minScale, maxScale  = 50, 200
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
	Scale                   int                // percent
	Positions               []position         // only for the custom layout
	SundayFirst             bool               // the week starts on Sunday
	DayFrames               string             // shape around the day numbers; empty = none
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
	if offset == 0 {
		return monthStyle{16, 20, 28, 80} // the current month stands out by default
	}
	return monthStyle{16, 20, 28, 67}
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

func (k *calendar) setStyle(offset int, s monthStyle) {
	if k.Styles == nil {
		k.Styles = map[int]monthStyle{}
	}
	s.Opacity = min(max(s.Opacity, 0), 100)
	k.Styles[offset] = s
}

// position of a month in the grid. Columns are counted from the right edge, so
// that calendars stay in their corner when the resolution changes.
type position struct{ Offset, Column, Row int }

func defaultCalendar() calendar {
	return calendar{MonthsBack: 1, MonthsAhead: 1, Mode: layoutStacked, Scale: defaultScale}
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
func (k calendar) grid(w, h int) (pal, rows int) {
	s := k.scaleFor(w, h)
	pal = int((float64(w)/s - 2*calMargin + calGap) / (calWidth + calGap))
	rows = int((float64(h)/s - calMargin - calTaskbar + calGap) / (calHeight + calGap))
	return max(1, pal), max(1, rows)
}

// arrange places every month. If they do not all fit, the ones closest to the
// current month are kept.
func (k calendar) arrange(w, h int) []position {
	k = k.normalized()
	pal, rows := k.grid(w, h)
	a, b := -k.MonthsBack, k.MonthsAhead
	for b-a+1 > pal*rows {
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
				p.Column < 0 || p.Column >= pal || p.Row < 0 || p.Row >= rows {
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
			for x := 0; x < pal; x++ {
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
			p.Column, p.Row = min(n, pal)-1-i%pal, i/pal
		}
		res = append(res, p)
	}
	return res
}

// move puts a month in the given cell, swapping places if it is taken.
func (k calendar) move(offset, columnOf, rowHeight, w, h int) calendar {
	pos := k.arrange(w, h)
	var oldPos position
	for _, p := range pos {
		if p.Offset == offset {
			oldPos = p
		}
	}
	for i := range pos {
		if pos[i].Offset == offset {
			pos[i].Column, pos[i].Row = columnOf, rowHeight
		} else if pos[i].Column == columnOf && pos[i].Row == rowHeight {
			pos[i].Column, pos[i].Row = oldPos.Column, oldPos.Row
		}
	}
	k.Mode, k.Positions = layoutCustom, pos
	return k
}
