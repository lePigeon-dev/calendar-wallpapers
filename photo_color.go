package main

import (
	"bytes"
	"image"
	"math"
	"sync"
)

// p3Photo is a photo with Display P3 colors.
type p3Photo struct{ image.Image }

// isDisplayP3 reports whether a photo uses the Display P3 colors of iPhones.
// Windows shows wallpapers as sRGB, so without conversion they would look dull.
func isDisplayP3(file []byte) bool {
	head := file[:min(len(file), 512<<10)]
	return bytes.Contains(head, []byte("Display P3")) || bytes.Contains(head, []byte("colrnclx\x00\x0c")) || bytes.Contains(head, []byte("D\x00i\x00s\x00p\x00l\x00a\x00y\x00 \x00P\x003"))
}

var srgbTables = sync.OnceValue(func() (t struct {
	linear [256]float32
	gamma  [4097]uint8
}) {
	for i := range t.linear {
		v := float64(i) / 255
		if v <= 0.04045 {
			v /= 12.92
		} else {
			v = math.Pow((v+0.055)/1.055, 2.4)
		}
		t.linear[i] = float32(v)
	}
	for i := range t.gamma {
		v := float64(i) / 4096
		if v <= 0.0031308 {
			v *= 12.92
		} else {
			v = 1.055*math.Pow(v, 1/2.4) - 0.055
		}
		t.gamma[i] = uint8(v*255 + 0.5)
	}
	return
})

func displayP3ToSRGB(m *image.RGBA) {
	t := srgbTables()
	enc := func(v float32) uint8 { return t.gamma[int(max(0, min(v, 1))*4096+0.5)] }
	for i := 0; i+3 < len(m.Pix); i += 4 {
		r, g, b := t.linear[m.Pix[i]], t.linear[m.Pix[i+1]], t.linear[m.Pix[i+2]]
		m.Pix[i] = enc(1.2249401*r - 0.2249404*g)
		m.Pix[i+1] = enc(-0.0420569*r + 1.0420571*g)
		m.Pix[i+2] = enc(-0.0196376*r - 0.0786361*g + 1.0982735*b)
	}
}
