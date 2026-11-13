// Package xlsx is a minimal streaming XLSX writer (M1-T19's attendance
// export, shared with the gradebook export in M3-T22): one sheet of text and
// number cells, written row by row into the zip, so a large export never
// sits in memory. Enough for Excel, LibreOffice and Google Sheets.
package xlsx

import (
	"archive/zip"
	"bufio"
	"encoding/xml"
	"io"
	"strconv"
)

const (
	xlsxContentTypes = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/></Types>`
	xlsxRels = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`
	xlsxWorkbookRels = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`
)

func xlsxWorkbook(sheet string) string {
	var b []byte
	b = append(b, `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="`...)
	b = appendEscaped(b, sheet)
	b = append(b, `" sheetId="1" r:id="rId1"/></sheets></workbook>`...)
	return string(b)
}

func appendEscaped(b []byte, s string) []byte {
	var buf []byte
	w := &byteWriter{&buf}
	_ = xml.EscapeText(w, []byte(s))
	return append(b, buf...)
}

type byteWriter struct{ b *[]byte }

func (w *byteWriter) Write(p []byte) (int, error) { *w.b = append(*w.b, p...); return len(p), nil }

// Sheet writes the sheet's rows; Close finishes the file.
type Sheet struct {
	z   *zip.Writer
	w   *bufio.Writer
	row int
}

// New starts a workbook of one sheet named sheetName on out.
func New(out io.Writer, sheetName string) (*Sheet, error) {
	z := zip.NewWriter(out)
	for name, body := range map[string]string{
		"[Content_Types].xml":        xlsxContentTypes,
		"_rels/.rels":                xlsxRels,
		"xl/workbook.xml":            xlsxWorkbook(sheetName),
		"xl/_rels/workbook.xml.rels": xlsxWorkbookRels,
	} {
		f, err := z.Create(name)
		if err != nil {
			return nil, err
		}
		if _, err := io.WriteString(f, body); err != nil {
			return nil, err
		}
	}
	f, err := z.Create("xl/worksheets/sheet1.xml")
	if err != nil {
		return nil, err
	}
	w := bufio.NewWriter(f)
	_, err = w.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`)
	return &Sheet{z: z, w: w}, err
}

// Cell is one cell: a number when Num is set (stored as a number, shown
// with the reader's decimal mark: a comma in a French-locale Excel), else
// Text (an inline string, never a formula; empty leaves the cell blank).
type Cell struct {
	Text string
	Num  *float64
}

// Text is a text cell.
func Text(s string) Cell { return Cell{Text: s} }

// Num is a number cell (nil: a blank cell).
func Num(v *float64) Cell { return Cell{Num: v} }

// WriteText adds a row of text cells.
func (x *Sheet) WriteText(cells []string) error {
	row := make([]Cell, len(cells))
	for i, c := range cells {
		row[i] = Text(c)
	}
	return x.Write(row)
}

// Write adds a row of cells.
func (x *Sheet) Write(cells []Cell) error {
	x.row++
	b := []byte(`<row r="` + strconv.Itoa(x.row) + `">`)
	for _, c := range cells {
		switch {
		case c.Num != nil:
			b = append(b, `<c><v>`...)
			b = strconv.AppendFloat(b, *c.Num, 'f', -1, 64)
			b = append(b, `</v></c>`...)
		case c.Text == "":
			b = append(b, `<c/>`...)
		default:
			b = append(b, `<c t="inlineStr"><is><t xml:space="preserve">`...)
			b = appendEscaped(b, c.Text)
			b = append(b, `</t></is></c>`...)
		}
	}
	b = append(b, `</row>`...)
	_, err := x.w.Write(b)
	return err
}

// Close finishes the sheet and the file.
func (x *Sheet) Close() error {
	if _, err := x.w.WriteString(`</sheetData></worksheet>`); err != nil {
		return err
	}
	if err := x.w.Flush(); err != nil {
		return err
	}
	return x.z.Close()
}
