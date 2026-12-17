package main

import "image"

type selectionGesture struct {
	original image.Rectangle
	start    image.Point
	xEdge    int
	yEdge    int
	moving   bool
}

func beginSelection(original image.Rectangle, point image.Point) selectionGesture {
	const tolerance = 6
	gesture := selectionGesture{original: original, start: point}
	if original.Empty() || !point.In(original.Inset(-tolerance)) {
		return gesture
	}
	gesture.xEdge = nearestSelectionEdge(point.X, original.Min.X, original.Max.X, tolerance)
	gesture.yEdge = nearestSelectionEdge(point.Y, original.Min.Y, original.Max.Y, tolerance)
	gesture.moving = gesture.xEdge == 0 && gesture.yEdge == 0
	return gesture
}

func nearestSelectionEdge(point, lo, hi, tolerance int) int {
	fromLow, fromHigh := max(point-lo, lo-point), max(point-hi, hi-point)
	switch {
	case fromLow <= tolerance && fromLow <= fromHigh:
		return -1
	case fromHigh <= tolerance:
		return 1
	default:
		return 0
	}
}

func (gesture selectionGesture) update(point image.Point, limits image.Rectangle) image.Rectangle {
	delta := point.Sub(gesture.start)
	r := gesture.original
	if gesture.moving {
		delta.X = clamp(delta.X, limits.Min.X-r.Min.X, limits.Max.X-r.Max.X)
		delta.Y = clamp(delta.Y, limits.Min.Y-r.Min.Y, limits.Max.Y-r.Max.Y)
		return r.Add(delta)
	}
	if gesture.xEdge == 0 && gesture.yEdge == 0 {
		return (image.Rectangle{Min: gesture.start, Max: point}).Canon().Intersect(limits)
	}
	switch gesture.xEdge {
	case -1:
		r.Min.X = clamp(r.Min.X+delta.X, limits.Min.X, r.Max.X-1)
	case 1:
		r.Max.X = clamp(r.Max.X+delta.X, r.Min.X+1, limits.Max.X)
	}
	switch gesture.yEdge {
	case -1:
		r.Min.Y = clamp(r.Min.Y+delta.Y, limits.Min.Y, r.Max.Y-1)
	case 1:
		r.Max.Y = clamp(r.Max.Y+delta.Y, r.Min.Y+1, limits.Max.Y)
	}
	return r
}
