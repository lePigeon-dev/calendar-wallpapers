package main

import "embed"

// Bundled fonts, all under the SIL Open Font License (see fonts/). Except for
// Inter they are reduced to the needed characters by tools/fonts.py.
var (
	//go:embed fonts/Inter-Medium.otf
	interMedium []byte
	//go:embed fonts/Inter-Bold.otf
	interBold []byte
	//go:embed fonts/Nunito-Medium.ttf
	nunitoMedium []byte
	//go:embed fonts/Nunito-Bold.ttf
	nunitoBold []byte
	//go:embed fonts/Bitter-Medium.ttf
	bitterMedium []byte
	//go:embed fonts/Bitter-Bold.ttf
	bitterBold []byte
	//go:embed fonts/Oswald-Medium.ttf
	oswaldMedium []byte
	//go:embed fonts/Oswald-Bold.ttf
	oswaldBold []byte
	//go:embed fonts/Caveat-Medium.ttf
	caveatMedium []byte
	//go:embed fonts/Caveat-Bold.ttf
	caveatBold []byte
)

const defaultFont = "inter"

type fontFamily struct {
	medium, bold []byte
	scale        float64 // evens out the apparent size
}

var fontFamilies = map[string]fontFamily{
	"inter":  {interMedium, interBold, 1},
	"nunito": {nunitoMedium, nunitoBold, 1.05},
	"bitter": {bitterMedium, bitterBold, 1},
	"oswald": {oswaldMedium, oswaldBold, 1},
	"caveat": {caveatMedium, caveatBold, 1.35},
}

// fontOrder is the order of fonts in the window.
var fontOrder = []string{"inter", "nunito", "bitter", "oswald", "caveat"}

// wordFont draws month and day names in languages that the families above do not
// support.
type wordFont struct {
	medium, bold []byte
	scale        float64
}

//go:embed fonts/Words-*
var wordFontFiles embed.FS

var wordFonts = func() map[string]wordFont {
	m := map[string]wordFont{}
	for _, l := range []struct {
		code, ext string
		scale     float64
	}{{"ar", "ttf", 1.1}, {"fa", "ttf", 1.1}, {"ur", "ttf", 1.1}, {"hi", "ttf", 1.1}, {"bn", "ttf", 1.1}, {"zh", "otf", 1}, {"ja", "otf", 1}, {"ko", "otf", 1}} {
		medium, _ := wordFontFiles.ReadFile("fonts/Words-" + l.code + "-Medium." + l.ext)
		bold, _ := wordFontFiles.ReadFile("fonts/Words-" + l.code + "-Bold." + l.ext)
		m[l.code] = wordFont{medium, bold, l.scale}
	}
	return m
}()
