// Package xlsx is a minimal streaming XLSX writer (M1-T19's attendance
// export, shared with the gradebook export in M3-T22 and the survey export
// in SV-T05s): sheets of text and number cells, written row by row into the zip, so a large export never
// sits in memory. Enough for Excel, LibreOffice and Google Sheets.
package xlsx

import (
	"archive/zip"
	"bufio"
	"encoding/xml"
	"errors"
	"io"
	"strconv"
)

const (
	xlsxRels = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`
	xmlHead = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
`
)

func xlsxContentTypes(n int) string {
	b := []byte(xmlHead + `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>`)
	for i := 1; i <= n; i++ {
		b = append(b, `<Override PartName="/xl/worksheets/sheet`+strconv.Itoa(i)+`.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>`...)
	}
	return string(append(b, `</Types>`...))
}

func xlsxWorkbookRels(n int) string {
	b := []byte(xmlHead + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`)
	for i := 1; i <= n; i++ {
		id := strconv.Itoa(i)
		b = append(b, `<Relationship Id="rId`+id+`" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet`+id+`.xml"/>`...)
	}
	return string(append(b, `</Relationships>`...))
}

func xlsxWorkbook(sheets []string) string {
	b := []byte(xmlHead + `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets>`)
	for i, name := range sheets {
		id := strconv.Itoa(i + 1)
		b = append(b, `<sheet name="`...)
		b = appendEscaped(b, name)
		b = append(b, `" sheetId="`+id+`" r:id="rId`+id+`"/>`...)
	}
	return string(append(b, `</sheets></workbook>`...))
}

func appendEscaped(b []byte, s string) []byte {
	var buf []byte
	w := &byteWriter{&buf}
	_ = xml.EscapeText(w, []byte(s))
	return append(b, buf...)
}

type byteWriter struct{ b *[]byte }

func (w *byteWriter) Write(p []byte) (int, error) { *w.b = append(*w.b, p...); return len(p), nil }

// Book is a workbook of one or more sheets, written one after the other
// (SV-T05s: the survey export's responses, dictionary and log).
type Book struct {
	z      *zip.Writer
	sheets []string // named up front
	next   int
	cur    *Sheet
}

// NewBook starts a workbook on out whose sheets are named sheets (each at
// most 31 characters, none of []:*?/\), in order. The package parts come
// first in the file ([Content_Types].xml first), as before.
func NewBook(out io.Writer, sheets ...string) (*Book, error) {
	b := &Book{z: zip.NewWriter(out), sheets: sheets}
	for _, part := range []struct{ name, body string }{
		{"[Content_Types].xml", xlsxContentTypes(len(sheets))},
		{"_rels/.rels", xlsxRels},
		{"xl/workbook.xml", xlsxWorkbook(sheets)},
		{"xl/_rels/workbook.xml.rels", xlsxWorkbookRels(len(sheets))},
	} {
		f, err := b.z.Create(part.name)
		if err != nil {
			return nil, err
		}
		if _, err := io.WriteString(f, part.body); err != nil {
			return nil, err
		}
	}
	return b, nil
}

// Sheet ends the current sheet and starts the next one named in NewBook.
func (b *Book) Sheet() (*Sheet, error) {
	if err := b.endSheet(); err != nil {
		return nil, err
	}
	if b.next >= len(b.sheets) {
		return nil, errors.New("xlsx: no sheet left")
	}
	b.next++
	f, err := b.z.Create("xl/worksheets/sheet" + strconv.Itoa(b.next) + ".xml")
	if err != nil {
		return nil, err
	}
	w := bufio.NewWriter(f)
	_, err = w.WriteString(xmlHead + `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`)
	b.cur = &Sheet{book: b, w: w}
	return b.cur, err
}

func (b *Book) endSheet() error {
	if b.cur == nil {
		return nil
	}
	x := b.cur
	b.cur = nil
	if _, err := x.w.WriteString(`</sheetData></worksheet>`); err != nil {
		return err
	}
	return x.w.Flush()
}

// Close ends the last sheet and finishes the file; a sheet named and
// never started is written empty.
func (b *Book) Close() error {
	for b.next < len(b.sheets) {
		if _, err := b.Sheet(); err != nil {
			return err
		}
	}
	if err := b.endSheet(); err != nil {
		return err
	}
	return b.z.Close()
}

// Sheet writes a sheet's rows; Close finishes the file.
type Sheet struct {
	book *Book
	w    *bufio.Writer
	row  int
}

// New starts a workbook of one sheet named sheetName on out.
func New(out io.Writer, sheetName string) (*Sheet, error) {
	b, err := NewBook(out, sheetName)
	if err != nil {
		return nil, err
	}
	return b.Sheet()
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
func (x *Sheet) Close() error { return x.book.Close() }
