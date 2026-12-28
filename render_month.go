package main

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"strconv"
	"time"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// ---------- one month ----------

// calMetrics are the dimensions of one month at scale 1 (1080p screen). They
// grow when large text would not fit.
type calMetrics struct {
	width, height               float64
	titleY, weekdayY, firstRowY float64 // vertical centers
	colWidth, rowHeight         float64
	weekWidth                   float64 // column with week numbers, 0 if hidden
	titleSize, daySize, number  float64 // font sizes
	shape                       float64 // size of day frames
}

const sidePad = 12.0

func (k calendar) metrics() calMetrics {
	k = k.normalized()
	t := float64(k.TextScale) / 100
	m := calMetrics{titleSize: 20 * t, daySize: 14 * t, number: 18 * t, shape: 25, titleY: 22.8}
	if k.DayFrames != framesNone { // smaller digits, so that they fit in the shape
		m.number = 15 * t
	}
	m.shape = math.Max(25, m.number*1.25+6)
	m.colWidth = math.Max(40, m.number*1.25+8)
	m.rowHeight = math.Max(27, m.number*1.05)
	if k.DayFrames != framesNone || k.Today == todayBackground {
		m.colWidth = math.Max(m.colWidth, m.shape+3)
		m.rowHeight = math.Max(m.rowHeight, m.shape+2)
	}
	m.titleY = math.Max(22.8, 7.8+0.75*m.titleSize)
	m.weekdayY = m.titleY + math.Max(27.2, (m.titleSize+m.daySize)/2+10.2)
	m.firstRowY = m.weekdayY + math.Max(28.5, (m.daySize+m.rowHeight)/2+8)
	if k.WeekNumbers {
		m.weekWidth = math.Max(30, m.daySize*1.4+8)
	}
	m.width = 2*sidePad + 7*m.colWidth + m.weekWidth
	m.height = m.firstRowY + 5.5*m.rowHeight + 19
	return m
}

// monthImage is one rendered month. The text comes in two versions, and the one
// that is easier to read on the given photo is used.
type monthImage struct {
	r                   image.Rectangle
	background          *image.RGBA
	lightText, darkText *image.RGBA
	look                monthStyle
}

func (s monthStyle) fill() color.NRGBA {
	return color.NRGBA{s.R, s.G, s.B, uint8(s.Opacity * 255 / 100)}
}

// textFace draws text with a font and, for missing characters, with other fonts.
type textFace struct {
	fonts []*sfnt.Font
	faces []font.Face
	half  float64 // distance from the baseline to the vertical center
}

// newTextFace creates a face. sample is the text used for vertical centering.
func newTextFace(size float64, sample string, files ...[]byte) (*textFace, error) {
	t := &textFace{}
	for _, data := range files {
		if data == nil {
			continue
		}
		f, err := opentype.Parse(data)
		if err != nil {
			return nil, err
		}
		o, err := opentype.NewFace(f, &opentype.FaceOptions{Size: math.Max(1, math.Round(size)), DPI: 72, Hinting: font.HintingNone})
		if err != nil {
			return nil, err
		}
		t.fonts, t.faces = append(t.fonts, f), append(t.faces, o)
	}
	top, bottom := fixed.I(0), fixed.I(0)
	for _, r := range sample {
		if b, _, ok := t.face(r).GlyphBounds(r); ok {
			top, bottom = min(top, b.Min.Y), max(bottom, b.Max.Y)
		}
	}
	if sample == "0" {
		bottom = 0
	}
	t.half = -float64(top+bottom) / 128
	return t, nil
}

func (t *textFace) face(r rune) font.Face {
	var b sfnt.Buffer
	for i, f := range t.fonts {
		if g, err := f.GlyphIndex(&b, r); err == nil && g != 0 {
			return t.faces[i]
		}
	}
	return t.faces[0]
}

func (t *textFace) measure(s string) float64 {
	var w fixed.Int26_6
	for _, r := range s {
		a, _ := t.face(r).GlyphAdvance(r)
		w += a
	}
	return float64(w) / 64
}

// draw centers the text at cx, cy. Every text starts on a whole pixel, and with
// wholePixels every character does, otherwise the edges are blurred.
func (t *textFace) draw(canvas *image.RGBA, s string, cx, cy float64, c color.Color, wholePixels bool) {
	x := math.Round(cx-t.measure(s)/2) * 64
	d := font.Drawer{Dst: canvas, Src: image.NewUniform(c), Dot: fixed.Point26_6{X: fixed.Int26_6(x), Y: fixed.Int26_6(math.Round(cy+t.half) * 64)}}
	prev := rune(-1)
	for _, r := range s {
		f := t.face(r)
		if prev >= 0 && d.Face == f {
			d.Dot.X += f.Kern(prev, r)
		}
		d.Face, prev = f, r
		d.DrawString(string(r))
		if wholePixels {
			d.Dot.X = fixed.I(d.Dot.X.Round())
		}
	}
}

// monthFaces prepares the fonts of the chosen family and language.
type monthFaces struct{ title, weekday, number, bold *textFace }

func newMonthFaces(k calendar, m calMetrics, s float64) (*monthFaces, error) {
	family := fontFamilies[k.Font]
	inter := fontFamilies[defaultFont]
	words := wordFonts[language]
	files := func(bold bool) [][]byte {
		main, fallback, script := family.medium, inter.medium, words.medium
		if bold {
			main, fallback, script = family.bold, inter.bold, words.bold
		}
		if shapedLanguage() {
			return [][]byte{script, fallback}
		}
		return [][]byte{main, script, fallback}
	}
	size := family.scale * s
	digits, title, days := "0", "0", "0"
	if shapedLanguage() {
		size = s * words.scale
		digits, title, days = "123456789", "", ""
		for i := 1; i <= 12; i++ {
			title += string(rune(0xE000 + i))
		}
		for i := time.Sunday; i <= time.Saturday; i++ {
			days += dayGlyphs(i)
		}
	}
	// fit reduces the size until all texts are narrow enough.
	fit := func(px float64, bold bool, sample string, limit float64, texts ...string) (*textFace, error) {
		for {
			t, err := newTextFace(px, sample, files(bold)...)
			if err != nil {
				return nil, err
			}
			w := 0.0
			for _, x := range texts {
				w = math.Max(w, t.measure(x))
			}
			if w <= limit*s || px < 5 {
				return t, nil
			}
			px = math.Min(px-1, px*limit*s/w)
		}
	}
	var titles, weekdays []string
	for i := 1; i <= 12; i++ {
		titles = append(titles, titleGlyphs(time.Date(2028, time.Month(i), 1, 0, 0, 0, 0, time.UTC)))
	}
	for i := time.Sunday; i <= time.Saturday; i++ {
		weekdays = append(weekdays, dayGlyphs(i))
	}
	var f monthFaces
	var err error
	if f.title, err = fit(m.titleSize*size, true, title, m.width-2*sidePad, titles...); err != nil {
		return nil, err
	}
	if f.weekday, err = fit(m.daySize*size, false, days, m.colWidth-2, weekdays...); err != nil {
		return nil, err
	}
	limit := m.colWidth - 2
	if k.DayFrames != framesNone {
		limit = m.shape - 4
	}
	if f.number, err = fit(m.number*size, false, digits, limit, "28"); err != nil {
		return nil, err
	}
	if f.bold, err = fit(m.number*size, true, digits, limit, "28"); err != nil {
		return nil, err
	}
	return &f, nil
}

type textColors struct{ normal, header, sunday, holiday color.NRGBA }

func (c *rgb) or(auto color.NRGBA) color.NRGBA {
	if c == nil {
		return auto
	}
	return color.NRGBA{c.R, c.G, c.B, 255}
}

// textColors returns the user's colors, or colors that are readable on a dark
// (light text) or bright (dark text) background.
func (k calendar) textColors(darkText bool) textColors {
	normal, header, red := color.NRGBA{255, 255, 255, 255}, color.NRGBA{215, 220, 227, 255}, color.NRGBA{255, 168, 162, 255}
	if darkText {
		normal, header, red = color.NRGBA{18, 22, 30, 255}, color.NRGBA{50, 56, 66, 255}, color.NRGBA{170, 16, 20, 255}
	}
	if t := k.TextColor; t != nil {
		normal, header = color.NRGBA{t.R, t.G, t.B, 255}, color.NRGBA{t.R, t.G, t.B, 220}
	}
	return textColors{normal, header, k.SundayColor.or(red), k.HolidayColor.or(red)}
}

// luma is the apparent brightness, 0-255.
func luma(c color.NRGBA) int { return (299*int(c.R) + 587*int(c.G) + 114*int(c.B)) / 1000 }

// contrasting returns black or white, whichever stands out from c.
func contrasting(c color.NRGBA, alpha uint8) color.NRGBA {
	if luma(c) > 128 {
		return color.NRGBA{0, 0, 0, alpha}
	}
	return color.NRGBA{255, 255, 255, alpha}
}

// outline returns the color and width of the outline of a text, if it has one.
func (k calendar) outline(text color.NRGBA, look monthStyle, dark bool) (color.NRGBA, float64) {
	switch k.OutlineMode {
	case outlineNone:
		return color.NRGBA{}, 0
	case outlineCustom:
		c := k.OutlineColor.or(contrasting(text, 255))
		c.A = uint8(90 + 165*k.OutlineStrength/100)
		return c, 0.7 + 1.6*float64(k.OutlineStrength)/100
	}
	// Automatic: on a faint background, and when the user's color would be
	// hard to read.
	alpha := 0
	if look.Opacity < 50 {
		alpha = 110 - look.Opacity
	}
	if l := luma(text); dark && l > 150 || !dark && l < 90 {
		alpha = max(alpha, 150)
	}
	if alpha == 0 {
		return color.NRGBA{}, 0
	}
	return contrasting(text, uint8(alpha)), 1.1
}

// weekNumber returns the ISO number for weeks starting on Monday, and the number
// used in the USA for weeks starting on Sunday. d is the first day of the week.
func weekNumber(d time.Time, sundayFirst bool) int {
	if !sundayFirst {
		_, w := d.ISOWeek()
		return w
	}
	last := d.AddDate(0, 0, 6)
	newYear := time.Date(last.Year(), 1, 1, 12, 0, 0, 0, time.UTC)
	return (last.YearDay()-1+int(newYear.Weekday()))/7 + 1
}

// newMonthPainter prepares fonts and returns a function that draws one month
// at the given scale. today is highlighted if the user wants it.
func newMonthPainter(k calendar, s float64, today time.Time) (func(first time.Time, look monthStyle) monthImage, error) {
	k = k.normalized()
	m := k.metrics()
	faces, err := newMonthFaces(k, m, s)
	if err != nil {
		return nil, err
	}
	country := k.country()
	px := func(v float64) int { return int(math.Round(v * s)) }
	columnOf := func(d time.Weekday) int { // column of the given weekday, counted from the start of the week
		if k.SundayFirst {
			return int(d)
		}
		return (int(d) + 6) % 7
	}
	columnX := func(col int) float64 { // horizontal center in pixels
		x := sidePad + m.weekWidth + (float64(col)+0.5)*m.colWidth
		if rightToLeft() {
			x = m.width - x
		}
		return x * s
	}
	weekX := (sidePad + m.weekWidth/2 - 3) * s
	if rightToLeft() {
		weekX = m.width*s - weekX
	}

	return func(first time.Time, look monthStyle) monthImage {
		b := image.Rect(0, 0, px(m.width), px(m.height))
		g := monthImage{r: b, look: look, background: image.NewRGBA(b), lightText: image.NewRGBA(b), darkText: image.NewRGBA(b)}
		fillRoundRect(g.background, b, float64(px(14)), look.fill())

		days := first.AddDate(0, 1, -1).Day()
		start := columnOf(first.Weekday())
		todayDay := 0
		if k.Today != todayNone && today.Year() == first.Year() && today.Month() == first.Month() {
			todayDay = today.Day()
		}
		rowY := func(row int) float64 { return (m.firstRowY + float64(row)*m.rowHeight) * s }

		for _, dark := range []bool{false, true} {
			canvas, c := g.lightText, k.textColors(dark)
			if dark {
				canvas = g.darkText
			}
			dayColor := func(d int) color.NRGBA {
				date := first.AddDate(0, 0, d-1)
				switch {
				case k.Holidays && isHoliday(country, date):
					return c.holiday
				case date.Weekday() == time.Sunday:
					return c.sunday
				}
				return c.normal
			}

			drawDayFrames(canvas, k.DayFrames, m, s, days, func(d int) (float64, float64) {
				return columnX((start + d - 1) % 7), rowY((start + d - 1) / 7)
			}, dayColor)

			// text draws one text, or only its outline
			text := func(f *textFace, t string, x, y float64, col color.NRGBA, whole, outline bool) {
				if !outline {
					f.draw(canvas, t, x, y, col, whole)
					return
				}
				o, w := k.outline(col, look, dark)
				if w == 0 {
					return
				}
				w = math.Max(1, math.Round(w*s))
				offsets := [][2]float64{{w, 0}, {-w, 0}, {0, w}, {0, -w}}
				if k.OutlineMode == outlineCustom {
					q := math.Round(w * 0.7)
					offsets = append(offsets, [][2]float64{{q, q}, {-q, q}, {q, -q}, {-q, -q}}...)
				}
				for _, p := range offsets {
					f.draw(canvas, t, x+p[0], y+p[1], o, whole)
				}
			}
			all := func(outline bool) {
				text(faces.title, titleGlyphs(first), m.width*s/2, m.titleY*s, c.normal, false, outline)
				for d := time.Sunday; d <= time.Saturday; d++ {
					col := c.header
					if d == time.Sunday {
						col = c.sunday
					}
					text(faces.weekday, dayGlyphs(d), columnX(columnOf(d)), m.weekdayY*s, col, false, outline)
				}
				for d := 1; d <= days; d++ {
					if d != todayDay {
						text(faces.number, strconv.Itoa(d), columnX((start+d-1)%7), rowY((start+d-1)/7), dayColor(d), true, outline)
					}
				}
				if k.WeekNumbers {
					col := c.header
					col.A = 170
					for row := 0; row <= (start+days-1)/7; row++ {
						text(faces.weekday, strconv.Itoa(weekNumber(first.AddDate(0, 0, row*7-start), k.SundayFirst)), weekX, rowY(row), col, true, outline)
					}
				}
			}
			all(true)
			all(false)

			if todayDay > 0 {
				x, y := columnX((start+todayDay-1)%7), rowY((start+todayDay-1)/7)
				if k.Today == todayBackground {
					fill := k.TodayColor.or(c.normal)
					size := px(m.shape)
					r := image.Rect(0, 0, size, size).Add(image.Pt(int(math.Round(x-float64(size)/2)), int(math.Round(y-float64(size)/2))))
					radius := 6 * s
					switch k.DayFrames {
					case framesSquare:
						radius = 0
					case framesCircle:
						radius = float64(size) / 2
					case framesGrid:
						radius = 0
						r = gridCell(x, y, m, s)
					}
					blendRoundRect(canvas, r, radius, fill)
					faces.bold.draw(canvas, strconv.Itoa(todayDay), x, y, contrasting(fill, 255), true)
				} else {
					col := k.TodayColor.or(dayColor(todayDay))
					text(faces.bold, strconv.Itoa(todayDay), x, y, col, true, true)
					text(faces.bold, strconv.Itoa(todayDay), x, y, col, true, false)
				}
			}
		}
		return g
	}, nil
}

func gridCell(x, y float64, m calMetrics, s float64) image.Rectangle {
	round := func(v float64) int { return int(math.Round(v)) }
	line := max(1, round(s))
	return image.Rect(round(x-m.colWidth*s/2), round(y-m.rowHeight*s/2), round(x+m.colWidth*s/2)+line, round(y+m.rowHeight*s/2)+line)
}

// drawDayFrames draws pixel-aligned frames around the day numbers.
func drawDayFrames(canvas *image.RGBA, frames string, m calMetrics, s float64, days int, center func(day int) (float64, float64), dayColor func(day int) color.NRGBA) {
	if frames == framesNone {
		return
	}
	type masks struct{ line, inside *image.Alpha }
	byColor := map[color.NRGBA]masks{}
	var order []color.NRGBA
	thickness := max(1, int(math.Round(s)))
	for d := 1; d <= days; d++ {
		c := dayColor(d)
		if frames == framesGrid {
			c = dayColor(1)
			for i := 1; i <= 7; i++ { // the usual color, not the red one
				if n := dayColor(i); luma(n) != luma(c) && (luma(n) > luma(c)) == (luma(c) > 128) {
					c = n
				}
			}
		}
		k, found := byColor[c]
		if !found {
			k = masks{image.NewAlpha(canvas.Rect), image.NewAlpha(canvas.Rect)}
			byColor[c] = k
			order = append(order, c)
		}
		x, y := center(d)
		r, radius := gridCell(x, y, m, s), 0.0
		if frames != framesGrid {
			b := int(math.Round(m.shape * s))
			r = image.Rect(0, 0, b, b).Add(image.Pt(int(math.Round(x-float64(b)/2)), int(math.Round(y-float64(b)/2))))
			switch frames {
			case framesRounded:
				radius = 0.28 * m.shape * s
			case framesCircle:
				radius = float64(b) / 2
			}
		}
		frameMask(k.line, k.inside, r, radius, thickness)
	}
	for _, c := range order {
		k := byColor[c]
		c.A = 26
		draw.DrawMask(canvas, canvas.Rect, image.NewUniform(c), image.Point{}, k.inside, image.Point{}, draw.Over)
		c.A = 135
		draw.DrawMask(canvas, canvas.Rect, image.NewUniform(c), image.Point{}, k.line, image.Point{}, draw.Over)
	}
}

func renderMonths(w, h int, today time.Time, k calendar) ([]monthImage, error) {
	s, m := k.normalized().scaleFor(w, h), k.metrics()
	paint, err := newMonthPainter(k, s, today)
	if err != nil {
		return nil, err
	}
	var res []monthImage
	for _, p := range k.arrange(w, h) {
		g := paint(time.Date(today.Year(), today.Month()+time.Month(p.Offset), 1, 12, 0, 0, 0, time.UTC), k.monthStyle(p.Offset))
		x := float64(w) - (calMargin+m.width+float64(p.Column)*(m.width+calGap))*s
		y := (calMargin + float64(p.Row)*(m.height+calGap)) * s
		g.r = g.r.Add(image.Pt(int(math.Round(x)), int(math.Round(y))))
		res = append(res, g)
	}
	return res, nil
}
