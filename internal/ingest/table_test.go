package ingest

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"
)

var updateXLSX = flag.Bool("update-xlsx", false, "rewrite testdata/generic_2026.xlsx")

// syntheticXLSX is the generic cash template as a workbook, with the kinds of
// cells banks produce: built-in and custom date formats, a date-time, and an
// amount displayed without its decimals.
func syntheticXLSX(t *testing.T) []byte {
	t.Helper()
	f := excelize.NewFile()
	defer f.Close()
	sh := "Sheet1"
	f.SetSheetRow(sh, "A1", &[]any{"Date", "Description", "Amount", "Currency", "Institution"})
	builtin, _ := f.NewStyle(&excelize.Style{NumFmt: 14}) // displays as m/d/yy in US Excel
	custom := "dd/mm/yyyy hh:mm"
	withTime, _ := f.NewStyle(&excelize.Style{CustomNumFmt: &custom})
	noDecimals, _ := f.NewStyle(&excelize.Style{NumFmt: 1}) // "0": shows 12.34 as 12
	money := `#,##0.00;[Red](#,##0.00)`
	moneyStyle, _ := f.NewStyle(&excelize.Style{CustomNumFmt: &money})
	rows := []struct {
		date        time.Time
		style       int
		desc        string
		amount      float64
		amountStyle int
	}{
		{time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC), builtin, "Interest payment", 12.34, noDecimals},
		{time.Date(2026, 11, 5, 14, 30, 0, 0, time.UTC), withTime, "Example refund", -1234.5, moneyStyle},
	}
	for i, r := range rows {
		n := i + 2
		a := func(col string) string { c, _ := excelize.JoinCellName(col, n); return c }
		f.SetCellValue(sh, a("A"), r.date)
		f.SetCellStyle(sh, a("A"), a("A"), r.style)
		f.SetCellValue(sh, a("B"), r.desc)
		f.SetCellValue(sh, a("C"), r.amount)
		f.SetCellStyle(sh, a("C"), a("C"), r.amountStyle)
		f.SetCellValue(sh, a("D"), "EUR")
		f.SetCellValue(sh, a("E"), "Example Bank")
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestXLSX(t *testing.T) {
	path := filepath.Join("..", "..", "testdata", "generic_2026.xlsx")
	if *updateXLSX {
		if err := os.WriteFile(path, syntheticXLSX(t), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for name, data := range map[string][]byte{"generated": syntheticXLSX(t), "fixture": readTestdata(t, "generic_2026.xlsx")} {
		res, err := Parse(data, "")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if res.Profile != "generic" || len(res.Records) != 2 {
			t.Fatalf("%s: %+v", name, res)
		}
		a, b := res.Records[0], res.Records[1]
		if a.Date != "2026-03-04" || a.Amount.Minor != 1234 || a.Description != "Interest payment" {
			t.Errorf("%s: row 1 = %s %v %q (the date must be 4 March, not 3 April; decimals hidden by the format must be kept)", name, a.Date, a.Amount, a.Description)
		}
		if b.Date != "2026-11-05" || b.Amount.Minor != -123450 {
			t.Errorf("%s: row 2 = %s %v", name, b.Date, b.Amount)
		}
	}
}

func TestTableRefusalsAndCharsets(t *testing.T) {
	if _, err := Parse([]byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}, ""); err == nil || !strings.Contains(err.Error(), "old Excel .xls") {
		t.Errorf("xls: %v", err)
	}
	if _, err := Parse([]byte("PK\x03\x04not really a zip"), ""); err == nil || !strings.Contains(err.Error(), ".xlsx") {
		t.Errorf("broken xlsx: %v", err)
	}
	// PTSB's headers include the euro sign, which Windows-1252 writes as 0x80.
	ptsb := []byte("Date,Description,Money In (\x80),Money Out (\x80)\n05/01/2026,EXAMPLE CAF\xc9,,4.50\n")
	res, err := Parse(ptsb, "")
	if err != nil {
		t.Fatal(err)
	}
	if res.Profile != "ptsb" || res.Records[0].Description != "EXAMPLE CAFÉ" || res.Records[0].Amount.Minor != -450 {
		t.Fatalf("windows-1252 csv: %+v", res)
	}
	if !strings.Contains(strings.Join(res.Warnings, " "), "Windows-1252") {
		t.Error("reading as Windows-1252 must be stated")
	}
}
