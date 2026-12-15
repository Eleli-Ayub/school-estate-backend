package services

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"strings"
	"time"

	"github.com/go-pdf/fpdf"
	"github.com/xuri/excelize/v2"
)

type ExportTable struct {
	Title      string
	Subtitle   string
	SchoolName string
	Headers    []string
	Rows       [][]string
}

// ExportXLSX builds a formatted Excel (.xlsx) workbook.
func ExportXLSX(tbl ExportTable) ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()
	sheet := f.GetSheetName(0)

	_ = f.SetCellValue(sheet, "A1", tbl.SchoolName+" - "+tbl.Title)
	_ = f.SetCellValue(sheet, "A2", tbl.Subtitle+" | Generated "+time.Now().UTC().Format("2006-01-02 15:04 UTC"))

	for c, h := range tbl.Headers {
		cell, _ := excelize.CoordinatesToCellName(c+1, 4)
		_ = f.SetCellValue(sheet, cell, h)
	}
	for r, row := range tbl.Rows {
		for c, val := range row {
			cell, _ := excelize.CoordinatesToCellName(c+1, r+5)
			_ = f.SetCellValue(sheet, cell, val)
		}
	}

	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ExportPDF builds a crisp landscape PDF document using go-pdf/fpdf.
func ExportPDF(tbl ExportTable) ([]byte, error) {
	pdf := fpdf.New("L", "mm", "A4", "")
	pdf.SetMargins(12, 14, 12)
	pdf.AddPage()

	pdf.SetFont("Arial", "B", 15)
	pdf.Cell(0, 8, tbl.SchoolName)
	pdf.Ln(7)

	pdf.SetFont("Arial", "B", 12)
	pdf.Cell(0, 7, tbl.Title)
	pdf.Ln(6)

	pdf.SetFont("Arial", "", 9)
	pdf.Cell(0, 5, fmt.Sprintf("%s | Generated: %s", tbl.Subtitle, time.Now().UTC().Format("2006-01-02 15:04 UTC")))
	pdf.Ln(8)

	colCount := len(tbl.Headers)
	if colCount == 0 {
		colCount = 1
	}
	usableWidth := 273.0
	colWidth := usableWidth / float64(colCount)

	pdf.SetFillColor(29, 78, 216)
	pdf.SetTextColor(255, 255, 255)
	pdf.SetFont("Arial", "B", 8.5)
	for _, h := range tbl.Headers {
		pdf.CellFormat(colWidth, 7, truncate(h, 24), "1", 0, "L", true, 0, "")
	}
	pdf.Ln(-1)

	pdf.SetTextColor(15, 23, 42)
	pdf.SetFont("Arial", "", 8)
	for idx, row := range tbl.Rows {
		if idx%2 == 1 {
			pdf.SetFillColor(241, 245, 249)
		} else {
			pdf.SetFillColor(255, 255, 255)
		}
		for c := 0; c < colCount; c++ {
			val := ""
			if c < len(row) {
				val = row[c]
			}
			pdf.CellFormat(colWidth, 6.5, truncate(val, 28), "1", 0, "L", true, 0, "")
		}
		pdf.Ln(-1)
	}

	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ExportDOCX builds a genuine OpenXML Word (.docx) document with structured table & branding header.
func ExportDOCX(tbl ExportTable) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	addFile := func(name, content string) error {
		w, err := zw.Create(name)
		if err != nil {
			return err
		}
		_, err = w.Write([]byte(content))
		return err
	}

	contentTypes := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
  <Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
  <Default Extension="xml" ContentType="application/xml"/>
  <Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/>
</Types>`

	rels := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/>
</Relationships>`

	var doc strings.Builder
	doc.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>`)
	doc.WriteString(docxParagraph(tbl.SchoolName, true, 32))
	doc.WriteString(docxParagraph(tbl.Title, true, 24))
	doc.WriteString(docxParagraph(tbl.Subtitle+" | Generated "+time.Now().UTC().Format("2006-01-02 15:04 UTC"), false, 18))

	// Table
	doc.WriteString(`<w:tbl><w:tblPr><w:tblBorders><w:top w:val="single" w:sz="4" w:color="CBD5E1"/><w:bottom w:val="single" w:sz="4" w:color="CBD5E1"/><w:insideH w:val="single" w:sz="4" w:color="E2E8F0"/><w:insideV w:val="single" w:sz="4" w:color="E2E8F0"/></w:tblBorders></w:tblPr>`)
	doc.WriteString(`<w:tr>`)
	for _, h := range tbl.Headers {
		doc.WriteString(`<w:tc>` + docxParagraph(h, true, 18) + `</w:tc>`)
	}
	doc.WriteString(`</w:tr>`)
	for _, row := range tbl.Rows {
		doc.WriteString(`<w:tr>`)
		for _, cell := range row {
			doc.WriteString(`<w:tc>` + docxParagraph(cell, false, 18) + `</w:tc>`)
		}
		doc.WriteString(`</w:tr>`)
	}
	doc.WriteString(`</w:tbl></w:body></w:document>`)

	if err := addFile("[Content_Types].xml", contentTypes); err != nil {
		return nil, err
	}
	if err := addFile("_rels/.rels", rels); err != nil {
		return nil, err
	}
	if err := addFile("word/document.xml", doc.String()); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func docxParagraph(text string, bold bool, sizeHalfPts int) string {
	var esc bytes.Buffer
	_ = xml.EscapeText(&esc, []byte(text))
	bTag := ""
	if bold {
		bTag = "<w:b/>"
	}
	return fmt.Sprintf(`<w:p><w:r><w:rPr>%s<w:sz w:val="%d"/></w:rPr><w:t xml:space="preserve">%s</w:t></w:r></w:p>`, bTag, sizeHalfPts, esc.String())
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max-3] + "..."
}
