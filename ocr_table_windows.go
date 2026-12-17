package main

import (
	"slices"
	"sort"
	"strings"
)

type ocrWord struct {
	Text                string
	X, Y, Width, Height float64
}

func (w ocrWord) baseline() float64 { return w.Y + w.Height/2 }

type tableCell struct {
	left, right float64
	text        string
}

func inferOCRTable(words []ocrWord) [][]string {
	var heights []float64
	var ordered []ocrWord
	for _, word := range words {
		if word.Height > 0 && word.Width > 0 && strings.TrimSpace(word.Text) != "" {
			heights = append(heights, word.Height)
			ordered = append(ordered, word)
		}
	}
	if len(ordered) == 0 {
		return nil
	}
	slices.Sort(heights)
	typicalHeight := heights[len(heights)/2]
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].baseline() < ordered[j].baseline() })
	var lines [][]ocrWord
	for _, word := range ordered {
		if len(lines) == 0 || word.baseline()-lines[len(lines)-1][0].baseline() > typicalHeight*0.55 {
			lines = append(lines, nil)
		}
		lines[len(lines)-1] = append(lines[len(lines)-1], word)
	}

	rows := make([][]tableCell, 0, len(lines))
	var reference []tableCell
	for _, line := range lines {
		sort.SliceStable(line, func(i, j int) bool { return line[i].X < line[j].X })
		var cells []tableCell
		for _, word := range line {
			if len(cells) == 0 || word.X-cells[len(cells)-1].right >= typicalHeight*0.9 {
				cells = append(cells, tableCell{left: word.X, right: word.X + word.Width, text: word.Text})
				continue
			}
			last := &cells[len(cells)-1]
			last.right = max(last.right, word.X+word.Width)
			last.text += " " + word.Text
		}
		if len(cells) > len(reference) {
			reference = cells
		}
		rows = append(rows, cells)
	}

	boundaries := make([]float64, len(reference)-1)
	for i := range boundaries {
		left, right := reference[i].right, reference[i+1].left
		for _, row := range rows {
			if len(row) == len(reference) {
				left, right = max(left, row[i].right), min(right, row[i+1].left)
			}
		}
		if left > right {
			left, right = reference[i].right, reference[i+1].left
		}
		boundaries[i] = (left + right) / 2
	}
	table := make([][]string, len(rows))
	for y, row := range rows {
		table[y] = make([]string, len(reference))
		for _, cell := range row {
			column := sort.Search(len(boundaries), func(i int) bool { return boundaries[i] > (cell.left+cell.right)/2 })
			table[y][column] = normalizeOCRText(strings.TrimSpace(table[y][column] + " " + cell.text))
		}
	}
	return table
}

func formatOCRTable(rows [][]string) string {
	lines := make([]string, len(rows))
	for i, row := range rows {
		lines[i] = strings.Join(row, "\t")
	}
	return strings.Join(lines, "\n")
}

func parseOCRTable(text string) [][]string {
	text = strings.TrimSuffix(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	if text == "" {
		return nil
	}
	lines := strings.Split(text, "\n")
	rows := make([][]string, len(lines))
	for i, line := range lines {
		rows[i] = strings.Split(line, "\t")
	}
	return rows
}
