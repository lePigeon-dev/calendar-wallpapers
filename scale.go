package main

import (
	"image"
	"image/color"
	"math"
)

// scalePhoto scales the part crop of src into the part r of dst with the
// Catmull-Rom filter and blends it over what is there. golang.org/x/image does
// the same, but needs 32 bytes of memory for every pixel of the photo; here only a
// few rows are kept at a time.
func scalePhoto(dst *image.RGBA, r image.Rectangle, src image.Image, crop image.Rectangle) {
	columns, rows := filterWeights(r.Dx(), crop.Dx()), filterWeights(r.Dy(), crop.Dy())
	most := 0
	for _, w := range rows {
		most = max(most, len(w.weights))
	}
	pixels := make([]float32, 4*crop.Dx())
	cache := make([][]float32, most) // rows scaled horizontally; row y is at y%most
	for i := range cache {
		cache[i] = make([]float32, 4*r.Dx())
	}
	sum := make([]float32, 4*r.Dx())
	next := 0 // first source row that is not in the cache
	for y, w := range rows {
		for next = max(next, w.first); next < w.first+len(w.weights); next++ {
			readRow(pixels, src, crop, crop.Min.Y+next)
			scaleRow(cache[next%most], pixels, columns)
		}
		clear(sum)
		for i, k := range w.weights {
			for j, v := range cache[(w.first+i)%most] {
				sum[j] += v * k
			}
		}
		out := dst.Pix[dst.PixOffset(r.Min.X, r.Min.Y+y):]
		for i := 0; i < len(sum); i += 4 {
			a := min(max(sum[i+3], 0), 255)
			for c := range 3 {
				v := min(max(sum[i+c], 0), a)
				out[i+c] = uint8(v + float32(out[i+c])*(255-a)/255 + 0.5)
			}
			out[i+3] = uint8(a + float32(out[i+3])*(255-a)/255 + 0.5)
		}
	}
}

// pixelWeights tells which source pixels make up one pixel of the result.
type pixelWeights struct {
	first   int
	weights []float32
}

func filterWeights(to, from int) []pixelWeights {
	scale := float64(from) / float64(to)
	stretch := math.Max(scale, 1) // when shrinking, more pixels are averaged
	res := make([]pixelWeights, to)
	for i := range res {
		center := (float64(i)+0.5)*scale - 0.5
		first, last := max(int(math.Ceil(center-2*stretch)), 0), min(int(math.Floor(center+2*stretch)), from-1)
		w, total := make([]float32, last-first+1), 0.0
		for k := range w {
			v := catmullRom(math.Abs(center-float64(first+k)) / stretch)
			w[k] = float32(v)
			total += v
		}
		for k := range w {
			w[k] /= float32(total)
		}
		res[i] = pixelWeights{first, w}
	}
	return res
}

func catmullRom(t float64) float64 {
	switch {
	case t < 1:
		return (1.5*t-2.5)*t*t + 1
	case t < 2:
		return ((-0.5*t+2.5)*t-4)*t + 2
	}
	return 0
}

func scaleRow(out, in []float32, columns []pixelWeights) {
	for x, w := range columns {
		var r, g, b, a float32
		p := in[4*w.first:]
		for i, k := range w.weights {
			q := p[4*i : 4*i+4 : 4*i+4]
			r += q[0] * k
			g += q[1] * k
			b += q[2] * k
			a += q[3] * k
		}
		o := out[4*x : 4*x+4 : 4*x+4]
		o[0], o[1], o[2], o[3] = r, g, b, a
	}
}

// readRow reads a row of a photo as red, green, blue and alpha from 0 to 255,
// with colors already multiplied by alpha.
func readRow(out []float32, src image.Image, crop image.Rectangle, y int) {
	set := func(i int, r, g, b, a float32) {
		o := out[4*i : 4*i+4 : 4*i+4]
		o[0], o[1], o[2], o[3] = r, g, b, a
	}
	switch m := src.(type) {
	case *image.YCbCr:
		for x := crop.Min.X; x < crop.Max.X; x++ {
			c := m.COffset(x, y)
			r, g, b := color.YCbCrToRGB(m.Y[m.YOffset(x, y)], m.Cb[c], m.Cr[c])
			set(x-crop.Min.X, float32(r), float32(g), float32(b), 255)
		}
	case *image.RGBA:
		for i := range crop.Dx() {
			p := m.Pix[m.PixOffset(crop.Min.X+i, y):]
			set(i, float32(p[0]), float32(p[1]), float32(p[2]), float32(p[3]))
		}
	case image.RGBA64Image:
		for i := range crop.Dx() {
			c := m.RGBA64At(crop.Min.X+i, y)
			set(i, float32(c.R)/257, float32(c.G)/257, float32(c.B)/257, float32(c.A)/257)
		}
	default:
		for i := range crop.Dx() {
			r, g, b, a := src.At(crop.Min.X+i, y).RGBA()
			set(i, float32(r)/257, float32(g)/257, float32(b)/257, float32(a)/257)
		}
	}
}
