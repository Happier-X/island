package main

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"testing"
	"time"
)

func TestGIFMergeAndEncode(t *testing.T) {
	source := image.NewRGBA(image.Rect(0, 0, 1200, 1))
	source.SetRGBA(0, 0, color.RGBA{R: 255, A: 255})
	first := gifFrame(source)
	if first.Rect.Dx() != gifMaxSide || first.Rect.Dy() != 1 || first.ColorIndexAt(0, 0) != 224 {
		t.Fatalf("unexpected GIF frame: %v, first pixel %d", first.Rect, first.ColorIndexAt(0, 0))
	}
	source.SetRGBA(0, 0, color.RGBA{B: 255, A: 255})
	second := gifFrame(source)
	rec := &gifRecording{}
	rec.addFrame(first, 0)
	rec.addFrame(first, 125*time.Millisecond)
	rec.addFrame(second, 125*time.Millisecond)
	rec.animation.Delay[1] = 13

	var output bytes.Buffer
	if err := gif.EncodeAll(&output, &rec.animation); err != nil {
		t.Fatal(err)
	}
	decoded, err := gif.DecodeAll(&output)
	if err != nil {
		t.Fatal(err)
	}
	if len(decoded.Image) != 2 || decoded.Delay[0] != 26 || decoded.Delay[1] != 13 || decoded.LoopCount != 0 {
		t.Fatalf("unexpected animation: frames=%d, delays=%v, loops=%d", len(decoded.Image), decoded.Delay, decoded.LoopCount)
	}
}
