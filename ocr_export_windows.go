package main

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

const (
	packageRelationships = "http://schemas.openxmlformats.org/package/2006/relationships"
	officeRelationships  = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	partContentTypes     = "http://schemas.openxmlformats.org/package/2006/content-types"
	spreadsheetNS        = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
)

type documentPart struct{ name, content string }

func openXMLPackage(parts ...documentPart) ([]byte, error) {
	var data bytes.Buffer
	writer := zip.NewWriter(&data)
	for _, part := range parts {
		file, err := writer.Create(part.name)
		if err != nil {
			return nil, err
		}
		if _, err := file.Write([]byte(xml.Header + part.content)); err != nil {
			return nil, err
		}
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return data.Bytes(), nil
}

func contentTypes(overrides string) documentPart {
	return documentPart{"[Content_Types].xml", `<Types xmlns="` + partContentTypes + `">
<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
<Default Extension="xml" ContentType="application/xml"/>` + overrides + `</Types>`}
}

func relationshipPart(name, target, kind string) documentPart {
	return documentPart{name, `<Relationships xmlns="` + packageRelationships + `"><Relationship Id="rId1" Type="` +
		officeRelationships + "/" + kind + `" Target="` + target + `"/></Relationships>`}
}

func OCRWordDocument(text string) ([]byte, error) {
	var doc strings.Builder
	doc.WriteString(`<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>`)
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		doc.WriteString(`<w:p><w:r><w:t xml:space="preserve">`)
		_ = xml.EscapeText(&doc, []byte(line))
		doc.WriteString(`</w:t></w:r></w:p>`)
	}
	doc.WriteString(`</w:body></w:document>`)
	return openXMLPackage(
		contentTypes(`<Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/>`),
		relationshipPart("_rels/.rels", "word/document.xml", "officeDocument"),
		documentPart{"word/document.xml", doc.String()},
	)
}

func OCRWorkbook(rows [][]string) ([]byte, error) {
	var sheet strings.Builder
	sheet.WriteString(`<worksheet xmlns="` + spreadsheetNS + `"><sheetData>`)
	for y, row := range rows {
		fmt.Fprintf(&sheet, `<row r="%d">`, y+1)
		for x, value := range row {
			fmt.Fprintf(&sheet, `<c r="%s%d" t="inlineStr"><is><t xml:space="preserve">`, excelColumn(x), y+1)
			_ = xml.EscapeText(&sheet, []byte(value))
			sheet.WriteString(`</t></is></c>`)
		}
		sheet.WriteString(`</row>`)
	}
	sheet.WriteString(`</sheetData></worksheet>`)
	return openXMLPackage(
		contentTypes(`<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>
<Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>`),
		relationshipPart("_rels/.rels", "xl/workbook.xml", "officeDocument"),
		documentPart{"xl/workbook.xml", `<workbook xmlns="` + spreadsheetNS + `" xmlns:r="` + officeRelationships +
			`"><sheets><sheet name="截图识别" sheetId="1" r:id="rId1"/></sheets></workbook>`},
		relationshipPart("xl/_rels/workbook.xml.rels", "worksheets/sheet1.xml", "worksheet"),
		documentPart{"xl/worksheets/sheet1.xml", sheet.String()},
	)
}

func excelColumn(index int) string {
	var result string
	for n := index + 1; n > 0; n = (n - 1) / 26 {
		result = string(rune('A'+(n-1)%26)) + result
	}
	return result
}

func saveOCRExport(parent *mygo.Window, extension, label string, data []byte, report func(string)) {
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent: parent, Title: "导出 " + label,
		DefaultPath: "浮岛-" + time.Now().Format("20060102-150405") + "." + extension,
		Filters:     []mygo.FileFilter{{Name: label, Extensions: []string{extension}}},
	})
	switch {
	case err != nil:
		report("无法打开保存窗口")
	case path != "":
		if err := os.WriteFile(path, data, 0o644); err != nil {
			report("保存失败，请检查目标位置")
			return
		}
		report("已导出 " + label)
	}
}
