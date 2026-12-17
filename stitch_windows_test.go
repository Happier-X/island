package main

import (
	"bytes"
	"errors"
	"image"
	"math/rand/v2"
	"testing"
)

func TestScrollStitch(t *testing.T) {
	const width, viewHeight = 96, 160
	page := image.NewRGBA(image.Rect(0, 0, width, 300))
	random := rand.New(rand.NewPCG(8, 19))
	for i := 0; i < len(page.Pix); i += 4 {
		page.Pix[i], page.Pix[i+1], page.Pix[i+2], page.Pix[i+3] =
			byte(random.Uint32()), byte(random.Uint32()), byte(random.Uint32()), 255
	}
	frame := func(offset int) *image.RGBA {
		return copyPixels(page, image.Rect(0, offset, width, offset+viewHeight))
	}
	stitch := newScrollStitch(frame(0))
	if err := stitch.append(frame(0)); !errors.Is(err, errSameFrame) {
		t.Fatalf("duplicate frame: %v", err)
	}
	if err := stitch.append(frame(140)); !errors.Is(err, errNoOverlap) {
		t.Fatalf("insufficient overlap: %v", err)
	}
	for _, offset := range []int{68, 140} {
		if err := stitch.append(frame(offset)); err != nil {
			t.Fatalf("append frame at offset %d: %v", offset, err)
		}
	}
	if got := stitch.image(); got.Bounds() != page.Bounds() || !bytes.Equal(got.Pix, page.Pix) {
		t.Fatalf("stitched image %v does not reproduce the original page", got.Bounds())
	}
}
