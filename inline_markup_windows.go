package main

import (
	"image"

	"github.com/egoist/mygo/ui"
)

type inlineMarkup struct {
	doc    *markupDocument
	bitmap *ui.Bitmap
	active markup
}

func newInlineMarkup(snapshot *image.RGBA, crop image.Rectangle) *inlineMarkup {
	m := &inlineMarkup{doc: newMarkupDocument(snapshot.SubImage(crop))}
	m.refresh()
	return m
}

func (m *inlineMarkup) refresh() {
	m.bitmap = previewBitmap(m.doc.pixels)
}

func (m *inlineMarkup) step(delta int) {
	if len(m.active.points) > 0 {
		return
	}
	next := clamp(m.doc.applied+delta, 0, len(m.doc.edits))
	if next != m.doc.applied {
		m.doc.applied = next
		m.doc.rebuild()
		m.refresh()
	}
}

func (m *inlineMarkup) pointer(event ui.PointerEvent, viewport ui.Rect, tool markupTool, ink int) {
	if tool == textTool {
		return
	}
	point, inside := editorPixel(event.Window, viewport, m.doc.pixels.Bounds())
	switch event.Kind {
	case ui.PointerPress:
		if event.Button == 0 && inside {
			m.active = markup{tool: tool, points: []image.Point{point},
				width: markupBrushWidth(tool, defaultMarkupBrush), ink: markupColors[ink].ink}
		}
	case ui.PointerMove:
		if len(m.active.points) == 0 {
			return
		}
		if m.active.tool == penTool || m.active.tool == highlighterTool || len(m.active.points) == 1 {
			m.active.points = append(m.active.points, point)
		} else {
			m.active.points[1] = point
		}
	case ui.PointerRelease:
		if event.Button != 0 || len(m.active.points) == 0 {
			return
		}
		start := m.active.points[0]
		m.active.points = append(m.active.points, point)
		if m.active.tool == penTool || m.active.tool == highlighterTool ||
			start.X != point.X && start.Y != point.Y ||
			m.active.tool == arrowTool && start != point {
			m.doc.add(m.active)
			m.refresh()
		}
		m.active = markup{}
	case ui.PointerCancel:
		m.active = markup{}
	}
}

func (m *inlineMarkup) draw(p *ui.Painter, viewport ui.Rect) {
	p.Clip(viewport, 0, func() {
		p.Image(m.bitmap, viewport, ui.FillBox)
		if len(m.active.points) > 0 {
			drawMarkupPreview(p, viewport, m.doc.pixels.Bounds(), m.active)
		}
	})
}
