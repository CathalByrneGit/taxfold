package ingest

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
	"golang.org/x/text/encoding/charmap"
)

// readTable reads a statement file as a header and rows, whatever its
// container: CSV (UTF-8, or Windows-1252 as some Irish banks still write)
// or an Excel .xlsx workbook. Notes say how it was read, for warnings.
func readTable(data []byte) (header []string, rows [][]string, notes []string, err error) {
	switch {
	case bytes.HasPrefix(data, []byte{0xD0, 0xCF, 0x11, 0xE0}):
		return nil, nil, nil, errors.New("this is an old Excel .xls file; open it and save it as .xlsx or CSV")
	case bytes.HasPrefix(data, []byte("PK\x03\x04")):
		header, rows, err = readXLSX(data)
		return header, rows, nil, err
	}
	if !utf8.Valid(data) {
		dec, derr := charmap.Windows1252.NewDecoder().Bytes(data)
		if derr != nil {
			return nil, nil, nil, fmt.Errorf("the file is neither UTF-8 nor Windows-1252 text: %w", derr)
		}
		data = dec
		notes = append(notes, "the file is not UTF-8; it was read as Windows-1252 (common for Irish bank exports)")
	}
	header, rows, err = readCSV(data)
	return header, rows, notes, err
}

// Built-in Excel number formats that display a date (ECMA-376 18.8.30).
var builtinDateFormats = map[int]bool{14: true, 15: true, 16: true, 17: true, 22: true, 27: true, 30: true, 36: true, 45: false, 46: false, 47: false, 50: true, 57: true, 58: true}

var (
	quotedOrBracketed = regexp.MustCompile(`"[^"]*"|\[[^\]]*\]|\\.`)
	numberCell        = regexp.MustCompile(`^-?\d+(\.\d+)?([eE][-+]?\d+)?$`)
)

// isDateFormat reports whether a custom number format shows a date: it has a
// day or year token once quoted text and [colour]/[$-locale] parts are gone.
func isDateFormat(code string) bool {
	c := strings.ToLower(quotedOrBracketed.ReplaceAllString(code, ""))
	return strings.ContainsAny(c, "dy")
}

// readXLSX reads the first sheet that has data. Numbers come as stored, not
// as displayed (a format can hide decimals), and date-formatted cells become
// ISO dates, so day/month order cannot be misread.
func readXLSX(data []byte) ([]string, [][]string, error) {
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "password") || strings.Contains(strings.ToLower(err.Error()), "encrypt") {
			return nil, nil, errors.New("the workbook is password-protected; save an unprotected copy and try again")
		}
		return nil, nil, fmt.Errorf("not a readable .xlsx workbook: %w", err)
	}
	defer f.Close()
	dateStyle := map[int]bool{}
	isDate := func(sheet, cell string) bool {
		id, err := f.GetCellStyle(sheet, cell)
		if err != nil || id == 0 {
			return false
		}
		if v, ok := dateStyle[id]; ok {
			return v
		}
		st, err := f.GetStyle(id)
		v := err == nil && (builtinDateFormats[st.NumFmt] || (st.CustomNumFmt != nil && isDateFormat(*st.CustomNumFmt)))
		dateStyle[id] = v
		return v
	}
	for _, sheet := range f.GetSheetList() {
		raw, err := f.GetRows(sheet, excelize.Options{RawCellValue: true})
		if err != nil {
			return nil, nil, fmt.Errorf("sheet %q: %w", sheet, err)
		}
		var table [][]string
		for r, row := range raw {
			out := make([]string, len(row))
			for c, v := range row {
				v = strings.TrimSpace(v)
				if numberCell.MatchString(v) {
					cell, _ := excelize.CoordinatesToCellName(c+1, r+1)
					if isDate(sheet, cell) {
						if serial, err := strconv.ParseFloat(v, 64); err == nil {
							if t, err := excelize.ExcelDateToTime(serial, false); err == nil {
								v = t.Format("2006-01-02")
								if t.Hour() != 0 || t.Minute() != 0 || t.Second() != 0 {
									v = t.Format("2006-01-02 15:04:05")
								}
							}
						}
					}
				}
				out[c] = v
			}
			if !blank(out) {
				table = append(table, out)
			}
		}
		if len(table) < 2 {
			continue
		}
		header := table[0]
		for i, h := range header {
			header[i] = strings.ToLower(strings.TrimSpace(h))
		}
		return header, table[1:], nil
	}
	return nil, nil, errors.New("the workbook has no sheet with a header row and data")
}
