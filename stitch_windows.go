package main

import (
	"errors"
	"image"
	"image/draw"
	"math"
)

var (
	errSameFrame = errors.New("画面几乎没变，请先向下滚动")
	errNoOverlap = errors.New("找不到可靠的重叠，请少滚一些再试")
	errLongLimit = errors.New("已达长截图尺寸上限，可以结束拼接")
)

type scrollStitch struct {
	last   *image.RGBA
	chunks []*image.RGBA
	height int
}

func newScrollStitch(first *image.RGBA) *scrollStitch {
	return &scrollStitch{last: first, chunks: []*image.RGBA{first}, height: first.Bounds().Dy()}
}

func (s *scrollStitch) append(next *image.RGBA) error {
	offset, err := verticalOffset(s.last, next)
	if err != nil {
		return err
	}
	width, height := next.Bounds().Dx(), next.Bounds().Dy()
	if int64(width)*int64(s.height+offset) > 40_000_000 || s.height+offset > 32_000 {
		return errLongLimit
	}
	s.chunks = append(s.chunks, copyPixels(next, image.Rect(0, height-offset, width, height)))
	s.last = next
	s.height += offset
	return nil
}

func (s *scrollStitch) image() *image.RGBA {
	out := image.NewRGBA(image.Rect(0, 0, s.last.Bounds().Dx(), s.height))
	y := 0
	for _, chunk := range s.chunks {
		draw.Draw(out, chunk.Bounds().Add(image.Pt(0, y)), chunk, image.Point{}, draw.Src)
		y += chunk.Bounds().Dy()
	}
	return out
}

func verticalOffset(previous, next *image.RGBA) (int, error) {
	width, height := previous.Bounds().Dx(), previous.Bounds().Dy()
	if previous.Bounds() != next.Bounds() || width < 16 || height < 48 {
		return 0, errNoOverlap
	}
	if frameDifference(previous, next, 0, 32, 16) < 1.25 {
		return 0, errSameFrame
	}
	// Keep enough common content to reject offsets that only match a blank strip.
	maxOffset := height - max(32, height/4)
	scores := make([]float64, maxOffset+1)
	bestOffset, best := 0, math.Inf(1)
	for offset := 1; offset <= maxOffset; offset++ {
		score := frameDifference(previous, next, offset, 24, 12)
		scores[offset] = score
		if score < best {
			bestOffset, best = offset, score
		}
	}
	if best > 3 || frameDifference(previous, next, bestOffset, 56, 24) > 3 {
		return 0, errNoOverlap
	}
	for offset := 1; offset <= maxOffset; offset++ {
		if (offset < bestOffset-2 || offset > bestOffset+2) && scores[offset] <= best+0.3 &&
			frameDifference(previous, next, offset, 56, 24) <= best+0.5 {
			return 0, errNoOverlap
		}
	}
	return bestOffset, nil
}

func frameDifference(previous, next *image.RGBA, offset, rows, columns int) float64 {
	width := previous.Rect.Dx()
	overlap := previous.Rect.Dy() - offset
	margin := width / 12
	var difference int
	for row := 0; row < rows; row++ {
		y := (2*row + 1) * overlap / (2 * rows)
		for column := 0; column < columns; column++ {
			x := margin + (2*column+1)*(width-2*margin)/(2*columns)
			a := previous.PixOffset(x, y+offset)
			b := next.PixOffset(x, y)
			for channel := 0; channel < 3; channel++ {
				delta := int(previous.Pix[a+channel]) - int(next.Pix[b+channel])
				difference += max(delta, -delta)
			}
		}
	}
	return float64(difference) / float64(rows*columns*3)
}
