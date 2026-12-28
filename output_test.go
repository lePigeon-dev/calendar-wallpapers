package main

import (
	"image"
	"os"
	"path/filepath"
	"testing"
)

func TestMoveOutput(t *testing.T) {
	for _, old := range olderOutputs {
		for _, newExists := range []bool{false, true} {
			dir := t.TempDir()
			if err := savePNG(filepath.Join(dir, old, "a.png"), image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
				t.Fatal(err)
			}
			if newExists {
				os.MkdirAll(filepath.Join(dir, defaultOutput), 0o755)
				os.WriteFile(filepath.Join(dir, defaultOutput, "keep.txt"), nil, 0o644)
			}
			u := userSettings{Output: old}
			if !moveOutput(dir, &u) || u.Output != defaultOutput {
				t.Fatal("not moved", old, u.Output)
			}
			if _, err := os.Stat(filepath.Join(dir, defaultOutput, "a.png")); err != nil {
				t.Fatal(err)
			}
			left, _ := os.ReadDir(dir)
			if len(left) != 1 {
				t.Fatal("old folder left behind", left)
			}
			if moveOutput(dir, &u) {
				t.Fatal("moved twice")
			}
		}
	}
}
