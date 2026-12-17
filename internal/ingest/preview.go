package ingest

// ReadTable reads a CSV or .xlsx file as a header and rows, the way an import
// reads it, so a stored file can be shown as it was read.
func ReadTable(data []byte) ([]string, [][]string, error) {
	header, rows, _, err := readTable(data)
	return header, rows, err
}
