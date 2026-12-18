package main

import "testing"

func TestToolbarIcons(t *testing.T) {
	for name, icon := range toolbarIcons {
		if icon == nil {
			t.Fatalf("%s: nil icon", name)
		}
		if unsupported := icon.Unsupported(); len(unsupported) != 0 {
			t.Fatalf("%s: unsupported SVG features: %v", name, unsupported)
		}
		img := icon.Image(24, 24, nil)
		painted := false
		for i := 3; i < len(img.Pix); i += 4 {
			if img.Pix[i] != 0 {
				painted = true
				break
			}
		}
		if !painted {
			t.Fatalf("%s: rendered no pixels", name)
		}
	}
}
