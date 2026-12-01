package report

import (
	"bytes"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestICS(t *testing.T) {
	long := strings.Repeat("Pay €1,270; check figures. ", 8)
	var buf bytes.Buffer
	err := ICS(&buf, "taxfold deadlines", []Event{
		{UID: "file.cg1.2026@taxfold", Date: "2027-10-31", Summary: "File CG1, Form 11; pay", Detail: long + "\nline two\\"},
	}, time.Date(2026, 12, 1, 9, 30, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.HasSuffix(out, "END:VCALENDAR\r\n") || strings.Contains(strings.ReplaceAll(out, "\r\n", ""), "\n") {
		t.Fatal("every line must end in CRLF")
	}
	lines := strings.Split(strings.TrimSuffix(out, "\r\n"), "\r\n")
	for _, l := range lines {
		if len(l) > 75 {
			t.Errorf("line over 75 octets (%d): %q", len(l), l)
		}
		if !utf8.ValidString(l) {
			t.Errorf("fold broke a UTF-8 sequence: %q", l)
		}
	}
	unfolded := strings.ReplaceAll(out, "\r\n ", "")
	for _, want := range []string{
		"DTSTART;VALUE=DATE:20271031", "DTEND;VALUE=DATE:20271101", "DTSTAMP:20261201T093000Z",
		`SUMMARY:File CG1\, Form 11\; pay`, `\nline two\\`, `Pay €1\,270\; check figures.`,
		"PRODID:-//taxfold//taxfold//EN", "VERSION:2.0",
	} {
		if !strings.Contains(unfolded, want) {
			t.Errorf("missing %q", want)
		}
	}
	if err := ICS(&buf, "x", []Event{{UID: "bad", Date: "31/10/2027"}}, time.Now()); err == nil {
		t.Error("a bad date must be an error")
	}
}
