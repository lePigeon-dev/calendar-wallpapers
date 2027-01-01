package main

import (
	"bytes"
	"encoding/binary"
	"errors"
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
	"runtime/debug"
	"sync"
	"time"

	_ "github.com/gen2brain/h265/heic"
	_ "golang.org/x/image/bmp"
	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

// ---------- calendar on a photo ----------

func drawMonths(t *image.RGBA, months []monthImage) {
	areas := make([]area, len(months))
	for i, g := range months {
		areas[i] = area{g.r, g.look}
	}
	dark := darkTextStyles(t, areas)
	for _, g := range months {
		drawMonth(t, g, dark[g.look])
	}
}

func drawMonth(t *image.RGBA, g monthImage, dark bool) {
	text := g.lightText
	if dark {
		text = g.darkText
	}
	draw.Draw(t, g.r, g.background, image.Point{}, draw.Over)
	draw.Draw(t, g.r, text, image.Point{}, draw.Over)
}

// area is the place of one month on a photo.
type area struct {
	r    image.Rectangle
	look monthStyle
}

// darkTextStyles tells which backgrounds are so bright on this photo that white
// digits would be hard to read. Months with the same background always get the
// same automatic colors.
func darkTextStyles(t *image.RGBA, areas []area) map[monthStyle]bool {
	sum, n := map[monthStyle]float64{}, map[monthStyle]float64{}
	for _, a := range areas {
		sum[a.look] += brightness(t, a)
		n[a.look]++
	}
	dark := map[monthStyle]bool{}
	for look := range sum {
		dark[look] = sum[look]/n[look] > 0.30
	}
	return dark
}

// brightness is the average luminance (0-1) of the photo under a calendar background.
func brightness(t *image.RGBA, where area) float64 {
	lin := func(v float64) float64 { return math.Pow(v/255, 2.2) }
	r, look := where.r.Intersect(t.Bounds()), where.look
	a := float64(look.Opacity) / 100
	var sum, n float64
	step := max(1, r.Dx()/40)
	for y := r.Min.Y; y < r.Max.Y; y += step {
		for x := r.Min.X; x < r.Max.X; x += step {
			p := t.Pix[t.PixOffset(x, y):]
			mix := func(c, z uint8) float64 { return lin(float64(c)*a + float64(z)*(1-a)) }
			sum += 0.2126*mix(look.R, p[0]) + 0.7152*mix(look.G, p[1]) + 0.0722*mix(look.B, p[2])
			n++
		}
	}
	return sum / max(n, 1)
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

// blendRoundRect draws a translucent rounded box over the image.
func blendRoundRect(o *image.RGBA, r image.Rectangle, radius float64, c color.NRGBA) {
	t := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	fillRoundRect(t, t.Bounds(), radius, c)
	draw.Draw(o, r, t, image.Point{}, draw.Over)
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
	img = rotate(img, exifOrientation(b))
	if isDisplayP3(b) {
		return p3Photo{img}, nil
	}
	return img, nil
}

// photoMutex allows only one photo in full size in memory, because a large one
// takes over 100 MB.
var photoMutex sync.Mutex

// loadFitted reads a photo and scales it to the given size.
func loadFitted(filePath string, w, h int) (*image.RGBA, error) {
	photoMutex.Lock()
	defer photoMutex.Unlock()
	defer debug.FreeOSMemory() // give the memory back before the next photo
	img, err := load(filePath)
	if err != nil {
		return nil, err
	}
	if img.Bounds().Empty() {
		return nil, errors.New(tr("pusty obrazek", "empty image"))
	}
	return fitToScreen(img, w, h), nil
}

// fitToScreen crops the photo to the screen. Very different proportions, such as
// portrait photos, are shown whole on a blurred background.
func fitToScreen(src image.Image, w, h int) *image.RGBA {
	if p, ok := src.(p3Photo); ok {
		dst := fitToScreen(p.Image, w, h)
		displayP3ToSRGB(dst)
		return dst
	}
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
		scalePhoto(dst, dst.Bounds(), src, crop)
		return dst
	}
	mw, mh := max(8, w/16), max(8, h/16)
	smallImg := image.NewRGBA(image.Rect(0, 0, mw, mh))
	draw.Draw(smallImg, smallImg.Bounds(), image.Black, image.Point{}, draw.Src)
	xdraw.ApproxBiLinear.Scale(smallImg, smallImg.Bounds(), src, crop, xdraw.Over, nil)
	for i := 0; i < 3; i++ {
		smallImg = blur(smallImg, max(1, mh/22))
	}
	scalePhoto(dst, dst.Bounds(), smallImg, smallImg.Bounds())
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.NRGBA{0, 0, 0, 90}), image.Point{}, draw.Over)
	k = math.Min(scaleX, scaleY)
	nw, nh := int(sw*k+0.5), int(sh*k+0.5)
	r := image.Rect(0, 0, nw, nh).Add(image.Pt((w-nw)/2, (h-nh)/2))
	scalePhoto(dst, r, src, b)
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

// Own files are recognized by a tEXt chunk right after the PNG header.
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
	tmp := filePath + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	for _, part := range [][]byte{data[:pngPrefix], pngMarker, data[pngPrefix:]} {
		if err == nil {
			_, err = f.Write(part)
		}
	}
	err = errors.Join(err, f.Close())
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
	return rotated{src, o}
}

// rotated shows a photo turned according to its Exif orientation, without a copy
// in memory.
type rotated struct {
	image.Image
	orientation int
}

func (r rotated) Bounds() image.Rectangle {
	b := r.Image.Bounds()
	if r.orientation >= 5 {
		return image.Rect(0, 0, b.Dy(), b.Dx())
	}
	return image.Rect(0, 0, b.Dx(), b.Dy())
}

func (r rotated) At(x, y int) color.Color {
	b := r.Image.Bounds()
	right, bottom := b.Max.X-1, b.Max.Y-1
	switch r.orientation {
	case 2:
		return r.Image.At(right-x, b.Min.Y+y)
	case 3:
		return r.Image.At(right-x, bottom-y)
	case 4:
		return r.Image.At(b.Min.X+x, bottom-y)
	case 5:
		return r.Image.At(b.Min.X+y, b.Min.Y+x)
	case 6:
		return r.Image.At(b.Min.X+y, bottom-x)
	case 7:
		return r.Image.At(right-y, bottom-x)
	}
	return r.Image.At(right-y, b.Min.Y+x) // 8
}
