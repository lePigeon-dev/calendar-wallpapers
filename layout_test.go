package main

import "testing"

func TestLayout(t *testing.T) {
	for _, e := range [][2]int{{1920, 1080}, {1366, 768}, {2560, 1440}, {3440, 1440}, {1080, 1920}, {800, 600}} {
		for _, scalePct := range []int{75, 100, 125} {
			for _, tr := range []string{layoutStacked, layoutSide, layoutCustom} {
				for a := 0; a < 30; a += 3 {
					for b := 0; b < 30; b += 4 {
						k := calendar{MonthsBack: a, MonthsAhead: b, Mode: tr, Scale: scalePct, Positions: []position{{0, 99, 0}, {1, 0, 0}, {-1, 0, 0}}}
						cols, w := k.grid(e[0], e[1])
						pos := k.arrange(e[0], e[1])
						if len(pos) != min(a+b+1, cols*w) {
							t.Fatal(e, k, len(pos), cols, w)
						}
						z, found := map[[2]int]bool{}, false
						for _, p := range pos {
							m := [2]int{p.Column, p.Row}
							if z[m] || m[0] < 0 || m[1] < 0 || m[0] >= cols || m[1] >= w {
								t.Fatal("bad position", e, k, p)
							}
							z[m] = true
							found = found || p.Offset == 0
						}
						if !found {
							t.Fatal("current month missing", k)
						}
					}
				}
			}
			cols, w := calendar{Scale: scalePct}.grid(e[0], e[1])
			t.Log(e, scalePct, cols, w)
		}
	}
	k := defaultCalendar().move(0, 3, 1, 1920, 1080).move(1, 3, 1, 1920, 1080)
	t.Log(k.arrange(1920, 1080)) // 1 at (3,1), 0 where 1 used to be
}
