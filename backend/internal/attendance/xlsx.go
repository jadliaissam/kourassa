package attendance

import (
	"archive/zip"
	"bufio"
	"encoding/xml"
	"io"
	"strconv"
)

// A minimal streaming XLSX writer (M1-T19 export): one sheet of inline
// strings, written row by row into the zip, so a large export never sits in
// memory. Enough for Excel, LibreOffice and Google Sheets.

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

// xlsxSheet writes the sheet's rows; Close finishes the file.
type xlsxSheet struct {
	z   *zip.Writer
	w   *bufio.Writer
	row int
}

func newXLSX(out io.Writer, sheetName string) (*xlsxSheet, error) {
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
	return &xlsxSheet{z: z, w: w}, err
}

// Write adds a row of text cells (an empty cell is left out).
func (x *xlsxSheet) Write(cells []string) error {
	x.row++
	b := []byte(`<row r="` + strconv.Itoa(x.row) + `">`)
	for _, c := range cells {
		if c == "" {
			b = append(b, `<c/>`...)
			continue
		}
		b = append(b, `<c t="inlineStr"><is><t xml:space="preserve">`...)
		b = appendEscaped(b, c)
		b = append(b, `</t></is></c>`...)
	}
	b = append(b, `</row>`...)
	_, err := x.w.Write(b)
	return err
}

func (x *xlsxSheet) Close() error {
	if _, err := x.w.WriteString(`</sheetData></worksheet>`); err != nil {
		return err
	}
	if err := x.w.Flush(); err != nil {
		return err
	}
	return x.z.Close()
}
