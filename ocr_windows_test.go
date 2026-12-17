package main

import "testing"

func TestNormalizeOCRTextKeepsBilingualSpacing(t *testing.T) {
	got := normalizeOCRText("  浮 岛\t文 字 识 别 OCR 2026\r\n第二 行  ")
	want := "浮岛文字识别 OCR 2026\r\n第二行"
	if got != want {
		t.Fatalf("OCR text = %q; want %q", got, want)
	}
}
