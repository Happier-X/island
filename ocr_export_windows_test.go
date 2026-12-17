package main

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"strings"
	"testing"
)

func TestInferOCRTableKeepsEmptyCells(t *testing.T) {
	words := []ocrWord{
		{Text: "名称", X: 10, Y: 20, Width: 35, Height: 14},
		{Text: "数量", X: 170, Y: 21, Width: 30, Height: 14},
		{Text: "账号", X: 310, Y: 20, Width: 30, Height: 14},
		{Text: "Blue", X: 10, Y: 50, Width: 29, Height: 14},
		{Text: "Pen", X: 44, Y: 49, Width: 23, Height: 15},
		{Text: "4", X: 196, Y: 50, Width: 7, Height: 14},
		{Text: "00123", X: 305, Y: 49, Width: 44, Height: 14},
		{Text: "红笔", X: 10, Y: 80, Width: 35, Height: 14},
		{Text: "00124", X: 305, Y: 82, Width: 44, Height: 14},
	}
	want := "名称\t数量\t账号\nBlue Pen\t4\t00123\n红笔\t\t00124"
	if got := formatOCRTable(inferOCRTable(words)); got != want {
		t.Fatalf("table = %q; want %q", got, want)
	}
}

func TestOCRExportsValidXMLAndTextCells(t *testing.T) {
	document, err := OCRWordDocument("浮岛 <截图>\n第二行")
	if err != nil {
		t.Fatal(err)
	}
	part := readPackagePart(t, document, "word/document.xml")
	if !strings.Contains(part, "浮岛 &lt;截图&gt;") || strings.Count(part, "<w:p>") != 2 {
		t.Fatalf("unexpected Word content: %s", part)
	}

	book, err := OCRWorkbook(parseOCRTable("00123\t\t=4&6\n姓名\t金额"))
	if err != nil {
		t.Fatal(err)
	}
	part = readPackagePart(t, book, "xl/worksheets/sheet1.xml")
	if !strings.Contains(part, `r="C1" t="inlineStr"`) || !strings.Contains(part, "00123") ||
		!strings.Contains(part, "=4&amp;6") || strings.Contains(part, "<f>") {
		t.Fatalf("unexpected Excel content: %s", part)
	}
}

func readPackagePart(t *testing.T, data []byte, name string) string {
	t.Helper()
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	file, err := reader.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	content, err := io.ReadAll(file)
	if err != nil {
		t.Fatal(err)
	}
	decoder := xml.NewDecoder(bytes.NewReader(content))
	for {
		if _, err := decoder.Token(); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
	}
	return string(content)
}
