package roster

// XLSXForTest builds a workbook for the package's external tests.
func XLSXForTest(rows [][]string) []byte { return XLSX(rows, nil) }
