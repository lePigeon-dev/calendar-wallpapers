package main

import (
	"bytes"
	_ "embed"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"time"

	_ "golang.org/x/image/bmp"
	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

//go:embed fonts/Inter-Medium.otf
var fontMedium []byte

//go:embed fonts/Inter-Bold.otf
var fontBold []byte

// ---------- calendar ----------

// monthImage is one rendered month. The text comes in two versions, and the one
// that is easier to read on the given photo is used.
type monthImage struct {
	r                   image.Rectangle
	background          *image.RGBA
	lightText, darkText *image.RGBA
	look                monthStyle
}

func (s monthStyle) textColor() color.NRGBA {
	return color.NRGBA{s.R, s.G, s.B, uint8(s.Opacity * 255 / 100)}
}

func renderMonths(w, h int, today time.Time, k calendar) ([]monthImage, error) {
	s := k.normalized().scaleFor(w, h)
	px := func(v float64) int { return int(math.Round(v * s)) }

	face := func(ttf []byte, size float64) (font.Face, error) {
		f, err := opentype.Parse(ttf)
		if err != nil {
			return nil, err
		}
		return opentype.NewFace(f, &opentype.FaceOptions{Size: math.Max(1, math.Round(size*s)), DPI: 72, Hinting: font.HintingNone})
	}
	titleFace, err := face(fontBold, 20)
	if err != nil {
		return nil, err
	}
	weekdayFace, err := face(fontMedium, 14)
	if err != nil {
		return nil, err
	}
	frames := k.normalized().DayFrames
	numberSize, numberBaseline := 18.0, 85.0
	if frames != framesNone { // smaller digits, so that they fit in the shape
		numberSize, numberBaseline = 15, 84
	}
	numberFace, err := face(fontMedium, numberSize)
	if err != nil {
		return nil, err
	}
	const rowHeight, sidePad = 27.0, 12.0
	pal := (calWidth - 2*sidePad) / 7
	columnOf := func(d time.Weekday) int { // column of the given weekday
		if k.SundayFirst {
			return int(d)
		}
		return (int(d) + 6) % 7
	}

	labels := func(canvas *image.RGBA, dx, dy float64, first time.Time, kindNormal, header, sunday color.Color) {
		drawLabel := func(f font.Face, t string, cx, baseline float64, c color.Color) {
			d := font.Drawer{Dst: canvas, Src: image.NewUniform(c), Face: f}
			// Every text starts on a whole pixel, otherwise its edges are blurred.
			x := math.Round(cx*s+dx-float64(d.MeasureString(t))/128) * 64
			y := math.Round(baseline*s+dy) * 64
			d.Dot = fixed.Point26_6{X: fixed.Int26_6(x), Y: fixed.Int26_6(y)}
			if f != numberFace {
				d.DrawString(t)
				return
			}
			for _, r := range t {
				d.DrawString(string(r))
				d.Dot.X = fixed.I(d.Dot.X.Round())
			}
		}
		center := func(k int) float64 { return sidePad + (float64(k)+0.5)*pal }
		drawLabel(titleFace, monthNames[language][first.Month()-1]+" "+strconv.Itoa(first.Year()), calWidth/2, 30, kindNormal)
		for d := time.Sunday; d <= time.Saturday; d++ {
			c := header
			if d == time.Sunday {
				c = sunday
			}
			drawLabel(weekdayFace, weekdayNames[language][d], center(columnOf(d)), 55, c)
		}
		days := first.AddDate(0, 1, -1).Day()
		for d := 1; d <= days; d++ {
			pos := columnOf(first.Weekday()) + d - 1
			c := kindNormal
			if (int(first.Weekday())+d-1)%7 == 0 {
				c = sunday
			}
			drawLabel(numberFace, strconv.Itoa(d), center(pos%7), numberBaseline+float64(pos/7)*rowHeight, c)
		}
	}

	// drawFrames draws pixel-aligned frames around the day numbers.
	drawFrames := func(canvas *image.RGBA, first time.Time, kindNormal, sunday color.NRGBA) {
		if frames == framesNone {
			return
		}
		outlines := [2]*image.Alpha{image.NewAlpha(canvas.Rect), image.NewAlpha(canvas.Rect)}
		centers := [2]*image.Alpha{image.NewAlpha(canvas.Rect), image.NewAlpha(canvas.Rect)}
		thickness := max(1, int(math.Round(s)))
		days := first.AddDate(0, 1, -1).Day()
		for d := 1; d <= days; d++ {
			pos := columnOf(first.Weekday()) + d - 1
			nd := 0
			if (int(first.Weekday())+d-1)%7 == 0 && frames != framesGrid {
				nd = 1
			}
			cx, cy := (sidePad+(float64(pos%7)+0.5)*pal)*s, (78.5+float64(pos/7)*rowHeight)*s
			var r image.Rectangle
			radius := 0.0
			if frames == framesGrid {
				px := func(v float64) int { return int(math.Round(v)) }
				r = image.Rect(px(cx-pal*s/2), px(cy-rowHeight*s/2), px(cx+pal*s/2)+thickness, px(cy+rowHeight*s/2)+thickness)
			} else {
				b := int(math.Round(25 * s))
				x, y := int(math.Round(cx-float64(b)/2)), int(math.Round(cy-float64(b)/2))
				r = image.Rect(x, y, x+b, y+b)
				switch frames {
				case framesRounded:
					radius = 7 * s
				case framesCircle:
					radius = float64(b) / 2
				}
			}
			frameMask(outlines[nd], centers[nd], r, radius, thickness)
		}
		for i, c := range []color.NRGBA{kindNormal, sunday} {
			c.A = 26
			draw.DrawMask(canvas, canvas.Rect, image.NewUniform(c), image.Point{}, centers[i], image.Point{}, draw.Over)
			c.A = 135
			draw.DrawMask(canvas, canvas.Rect, image.NewUniform(c), image.Point{}, outlines[i], image.Point{}, draw.Over)
		}
	}

	var res []monthImage
	for _, p := range k.arrange(w, h) {
		first := time.Date(today.Year(), today.Month()+time.Month(p.Offset), 1, 12, 0, 0, 0, time.UTC)
		x0 := float64(w)/s - calMargin - calWidth - float64(p.Column)*(calWidth+calGap)
		y0 := calMargin + float64(p.Row)*(calHeight+calGap)
		look := k.monthStyle(p.Offset)
		g := monthImage{r: image.Rect(px(x0), px(y0), px(x0+calWidth), px(y0+calHeight)), look: look}
		b := image.Rect(0, 0, g.r.Dx(), g.r.Dy())
		g.background, g.lightText, g.darkText = image.NewRGBA(b), image.NewRGBA(b), image.NewRGBA(b)
		fillRoundRect(g.background, b, float64(px(14)), look.textColor())

		drawFrames(g.lightText, first, color.NRGBA{255, 255, 255, 255}, color.NRGBA{255, 168, 162, 255})
		drawFrames(g.darkText, first, color.NRGBA{18, 22, 30, 255}, color.NRGBA{170, 16, 20, 255})
		if look.Opacity < 50 { // on a faint background the digits get an outline
			a := uint8(110 - look.Opacity)
			o := math.Max(1, math.Round(1.1*s))
			for _, q := range [][2]float64{{o, 0}, {-o, 0}, {0, o}, {0, -o}} {
				shadow := color.NRGBA{0, 0, 0, a}
				labels(g.lightText, q[0], q[1], first, shadow, shadow, shadow)
				shadow = color.NRGBA{255, 255, 255, a}
				labels(g.darkText, q[0], q[1], first, shadow, shadow, shadow)
			}
		}
		labels(g.lightText, 0, 0, first, color.NRGBA{255, 255, 255, 255}, color.NRGBA{215, 220, 227, 255}, color.NRGBA{255, 168, 162, 255})
		labels(g.darkText, 0, 0, first, color.NRGBA{18, 22, 30, 255}, color.NRGBA{50, 56, 66, 255}, color.NRGBA{170, 16, 20, 255})
		res = append(res, g)
	}
	return res, nil
}

func drawMonths(t *image.RGBA, months []monthImage) {
	for _, g := range months {
		label := g.lightText
		if needsDarkText(t, g.r, g.look) {
			label = g.darkText
		}
		draw.Draw(t, g.r, g.background, image.Point{}, draw.Over)
		draw.Draw(t, g.r, label, image.Point{}, draw.Over)
	}
}

// needsDarkText reports whether the photo with the calendar background on top
// is so bright that white digits would be hard to read.
func needsDarkText(t *image.RGBA, r image.Rectangle, look monthStyle) bool {
	lin := func(v float64) float64 { return math.Pow(v/255, 2.2) }
	a := float64(look.Opacity) / 100
	var sum, n float64
	r = r.Intersect(t.Bounds())
	step := max(1, r.Dx()/40)
	for y := r.Min.Y; y < r.Max.Y; y += step {
		for x := r.Min.X; x < r.Max.X; x += step {
			p := t.Pix[t.PixOffset(x, y):]
			mix := func(c, z uint8) float64 { return lin(float64(c)*a + float64(z)*(1-a)) }
			sum += 0.2126*mix(look.R, p[0]) + 0.7152*mix(look.G, p[1]) + 0.0722*mix(look.B, p[2])
			n++
		}
	}
	return n > 0 && sum/n > 0.30
}

// frameMask writes the outline and the inside of a rounded box into masks.
func frameMask(outlineMask, center *image.Alpha, r image.Rectangle, radius float64, thickness int) {
	coverage := func(r image.Rectangle, radius, x, y float64) float64 {
		cx, cy := float64(r.Min.X+r.Max.X)/2, float64(r.Min.Y+r.Max.Y)/2
		dx := math.Max(math.Abs(x-cx)-(float64(r.Dx())/2-radius), 0)
		dy := math.Max(math.Abs(y-cy)-(float64(r.Dy())/2-radius), 0)
		return math.Min(math.Max(radius-math.Hypot(dx, dy)+0.5, 0), 1)
	}
	inner := r.Inset(thickness)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if !(image.Point{X: x, Y: y}).In(outlineMask.Rect) {
				continue
			}
			fx, fy := float64(x)+0.5, float64(y)+0.5
			w := coverage(inner, math.Max(radius-float64(thickness), 0), fx, fy)
			l := math.Max(coverage(r, radius, fx, fy)-w, 0)
			i := outlineMask.PixOffset(x, y)
			outlineMask.Pix[i] = max(outlineMask.Pix[i], uint8(l*255+0.5))
			center.Pix[i] = max(center.Pix[i], uint8(w*255+0.5))
		}
	}
}

func fillRoundRect(img *image.RGBA, r image.Rectangle, radius float64, c color.NRGBA) {
	cx, cy := float64(r.Min.X+r.Max.X)/2, float64(r.Min.Y+r.Max.Y)/2
	hx, hy := float64(r.Dx())/2-radius, float64(r.Dy())/2-radius
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			dx := math.Max(math.Abs(float64(x)+0.5-cx)-hx, 0)
			dy := math.Max(math.Abs(float64(y)+0.5-cy)-hy, 0)
			a := math.Min(math.Max(radius-math.Hypot(dx, dy)+0.5, 0), 1)
			if a > 0 {
				k := c
				k.A = uint8(float64(c.A)*a + 0.5)
				img.Set(x, y, k)
			}
		}
	}
}

// ---------- image ----------

func load(filePath string) (image.Image, error) {
	b, err := os.ReadFile(filePath)
	if err != nil {
		return nil, err
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	return rotate(img, exifOrientation(b)), nil
}

// fitToScreen scales the photo exactly to the screen size. Similar proportions
// are cropped at the edges. Very different ones, such as portrait photos, are
// shown whole on a blurred background.
func fitToScreen(src image.Image, w, h int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), image.Black, image.Point{}, draw.Src) // background for transparent PNGs
	b := src.Bounds()
	sw, sh := float64(b.Dx()), float64(b.Dy())
	scaleX, scaleY := float64(w)/sw, float64(h)/sh

	k := math.Max(scaleX, scaleY)
	cw, ch := float64(w)/k, float64(h)/k
	x0, y0 := b.Min.X+int((sw-cw)/2), b.Min.Y+int((sh-ch)/2)
	crop := image.Rect(x0, y0, x0+max(1, int(cw+0.5)), y0+max(1, int(ch+0.5))).Intersect(b)

	if math.Min(scaleX, scaleY)/k >= 0.6 { // at most 40% of the photo is lost
		xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, crop, xdraw.Over, nil)
		return dst
	}
	mw, mh := max(8, w/16), max(8, h/16)
	smallImg := image.NewRGBA(image.Rect(0, 0, mw, mh))
	draw.Draw(smallImg, smallImg.Bounds(), image.Black, image.Point{}, draw.Src)
	xdraw.ApproxBiLinear.Scale(smallImg, smallImg.Bounds(), src, crop, xdraw.Over, nil)
	for i := 0; i < 3; i++ {
		smallImg = blur(smallImg, max(1, mh/22))
	}
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), smallImg, smallImg.Bounds(), xdraw.Src, nil)
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.NRGBA{0, 0, 0, 90}), image.Point{}, draw.Over)
	k = math.Min(scaleX, scaleY)
	nw, nh := int(sw*k+0.5), int(sh*k+0.5)
	r := image.Rect(0, 0, nw, nh).Add(image.Pt((w-nw)/2, (h-nh)/2))
	xdraw.CatmullRom.Scale(dst, r, src, b, xdraw.Over, nil)
	return dst
}

func blur(a *image.RGBA, r int) *image.RGBA {
	b := a.Bounds()
	for _, horizontal := range []bool{true, false} {
		n := image.NewRGBA(b)
		for y := 0; y < b.Dy(); y++ {
			for x := 0; x < b.Dx(); x++ {
				var sum [3]int
				for d := -r; d <= r; d++ {
					xx, yy := x, y
					if horizontal {
						xx = min(max(x+d, 0), b.Dx()-1)
					} else {
						yy = min(max(y+d, 0), b.Dy()-1)
					}
					p := a.PixOffset(xx, yy)
					for c := range sum {
						sum[c] += int(a.Pix[p+c])
					}
				}
				p := n.PixOffset(x, y)
				for c := range sum {
					n.Pix[p+c] = uint8(sum[c] / (2*r + 1))
				}
				n.Pix[p+3] = 255
			}
		}
		a = n
	}
	return a
}

const marker = "CalendarWallpapers"

// Every wallpaper contains a marker that lets the program recognize its own
// files. It is a tEXt chunk right after the PNG header.
const pngPrefix = 33 // signature (8) and IHDR chunk (25)

var pngMarker = pngChunk("tEXt", append([]byte("Software\x00"), marker...))

func pngChunk(chunkType string, data []byte) []byte {
	b := binary.BigEndian.AppendUint32(nil, uint32(len(data)))
	b = append(append(b, chunkType...), data...)
	return binary.BigEndian.AppendUint32(b, crc32.ChecksumIEEE(b[4:]))
}

func isOurFile(filePath string) bool {
	f, err := os.Open(filePath)
	if err != nil {
		return false
	}
	defer f.Close()
	b := make([]byte, pngPrefix+len(pngMarker))
	n, _ := io.ReadFull(f, b)
	b = b[:n]
	return (bytes.HasPrefix(b, []byte("\x89PNG")) && bytes.HasSuffix(b, pngMarker)) || isLegacyFile(b)
}

// savePNG writes the wallpaper. Windows compresses JPEG wallpapers again, which
// blurs the digits, but it leaves PNG files unchanged.
func savePNG(filePath string, img image.Image) error {
	if err := os.MkdirAll(filepath.Dir(filePath), 0o755); err != nil {
		return err
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		return err
	}
	data := b.Bytes()
	whole := append(append(append(make([]byte, 0, len(data)+len(pngMarker)), data[:pngPrefix]...), pngMarker...), data[pngPrefix:]...)
	tmp := filePath + ".tmp"
	err := os.WriteFile(tmp, whole, 0o644)
	// Windows may briefly hold the file that is shown as the wallpaper.
	for i := 0; err == nil && i < 6; i++ {
		e := os.Rename(tmp, filePath)
		if e == nil {
			return nil
		}
		if i == 5 {
			err = e
		}
		time.Sleep(300 * time.Millisecond)
	}
	os.Remove(tmp)
	return err
}

// exifOrientation reads how the camera was held (1 = normal).
func exifOrientation(b []byte) int {
	if len(b) < 4 || b[0] != 0xFF || b[1] != 0xD8 {
		return 1
	}
	for p := 2; p+4 <= len(b) && b[p] == 0xFF; {
		if b[p+1] == 0xDA {
			break
		}
		n := int(b[p+2])<<8 | int(b[p+3])
		if n < 2 || p+2+n > len(b) {
			break
		}
		seg := b[p+4 : p+2+n]
		if b[p+1] == 0xE1 && len(seg) > 14 && string(seg[:6]) == "Exif\x00\x00" {
			t := seg[6:]
			var bo binary.ByteOrder = binary.LittleEndian
			if t[0] == 'M' {
				bo = binary.BigEndian
			}
			o := int(bo.Uint32(t[4:]))
			if o < 8 || o+2 > len(t) {
				return 1
			}
			days := int(bo.Uint16(t[o:]))
			for i := 0; i < days && o+2+i*12+12 <= len(t); i++ {
				e := t[o+2+i*12:]
				if bo.Uint16(e) == 0x0112 {
					if v := int(bo.Uint16(e[8:])); v >= 1 && v <= 8 {
						return v
					}
				}
			}
			return 1
		}
		p += 2 + n
	}
	return 1
}

func rotate(src image.Image, o int) image.Image {
	if o <= 1 {
		return src
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	s := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(s, s.Bounds(), src, b.Min, draw.Src)
	dw, dh := w, h
	if o >= 5 {
		dw, dh = h, w
	}
	d := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var X, Y int
			switch o {
			case 2:
				X, Y = w-1-x, y
			case 3:
				X, Y = w-1-x, h-1-y
			case 4:
				X, Y = x, h-1-y
			case 5:
				X, Y = y, x
			case 6:
				X, Y = h-1-y, x
			case 7:
				X, Y = h-1-y, w-1-x
			case 8:
				X, Y = y, w-1-x
			}
			copy(d.Pix[d.PixOffset(X, Y):][:4], s.Pix[s.PixOffset(x, y):][:4])
		}
	}
	return d
}
