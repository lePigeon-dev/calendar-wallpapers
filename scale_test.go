package main

import (
	"image"
	"image/color"
	"image/draw"
	"math/rand"
	"testing"

	xdraw "golang.org/x/image/draw"
)

// The result must be the same as from golang.org/x/image.
func TestScalePhoto(t *testing.T) {
	random := rand.New(rand.NewSource(1))
	photo := image.NewNRGBA(image.Rect(3, 5, 403, 305))
	for y := photo.Rect.Min.Y; y < photo.Rect.Max.Y; y++ {
		for x := photo.Rect.Min.X; x < photo.Rect.Max.X; x++ {
			photo.Set(x, y, color.NRGBA{uint8(x), uint8(y), uint8(x*y/50 + random.Intn(60)), uint8(255 - random.Intn(3)*40)})
		}
	}
	for _, r := range []image.Rectangle{image.Rect(0, 0, 160, 90), image.Rect(20, 10, 140, 85), image.Rect(0, 0, 900, 700)} {
		for _, crop := range []image.Rectangle{photo.Rect, image.Rect(50, 40, 210, 130)} {
			got, want := image.NewRGBA(image.Rect(0, 0, 900, 700)), image.NewRGBA(image.Rect(0, 0, 900, 700))
			for _, m := range []*image.RGBA{got, want} {
				draw.Draw(m, m.Rect, image.Black, image.Point{}, draw.Src)
			}
			scalePhoto(got, r, photo, crop)
			xdraw.CatmullRom.Scale(want, r, photo, crop, xdraw.Over, nil)
			for i := range got.Pix {
				if d := int(got.Pix[i]) - int(want.Pix[i]); d < -2 || d > 2 {
					t.Fatalf("%v from %v: byte %d is %d, not %d", r, crop, i, got.Pix[i], want.Pix[i])
				}
			}
		}
	}
}

func TestRotate(t *testing.T) {
	m := image.NewGray(image.Rect(0, 0, 3, 2))
	copy(m.Pix, []uint8{1, 2, 3, 4, 5, 6})
	for o, want := range map[int][]uint8{1: {1, 2, 3, 4, 5, 6}, 2: {3, 2, 1, 6, 5, 4}, 3: {6, 5, 4, 3, 2, 1}, 4: {4, 5, 6, 1, 2, 3},
		5: {1, 4, 2, 5, 3, 6}, 6: {4, 1, 5, 2, 6, 3}, 7: {6, 3, 5, 2, 4, 1}, 8: {3, 6, 2, 5, 1, 4}} {
		r := rotate(m, o)
		var got []uint8
		for y := r.Bounds().Min.Y; y < r.Bounds().Max.Y; y++ {
			for x := r.Bounds().Min.X; x < r.Bounds().Max.X; x++ {
				got = append(got, r.At(x, y).(color.Gray).Y)
			}
		}
		if string(got) != string(want) {
			t.Errorf("orientation %d: %v, not %v", o, got, want)
		}
	}
}
