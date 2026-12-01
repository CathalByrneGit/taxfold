package report

import (
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf8"
)

// Event is one all-day calendar entry.
type Event struct {
	UID     string // stable across exports, so calendar apps update instead of duplicating
	Date    string // 2006-01-02
	Summary string
	Detail  string
}

// ICS writes events as an iCalendar (RFC 5545) file: CRLF line endings,
// escaped text and lines folded at 75 octets.
func ICS(w io.Writer, name string, events []Event, stamp time.Time) error {
	var b strings.Builder
	line := func(s string) { b.WriteString(fold(s)) }
	line("BEGIN:VCALENDAR")
	line("VERSION:2.0")
	line("PRODID:-//taxfold//taxfold//EN")
	line("CALSCALE:GREGORIAN")
	line("METHOD:PUBLISH")
	line("X-WR-CALNAME:" + escapeText(name))
	ts := stamp.UTC().Format("20060102T150405Z")
	for _, e := range events {
		day, err := time.Parse("2006-01-02", e.Date)
		if err != nil {
			return fmt.Errorf("ics: event %s: %w", e.UID, err)
		}
		line("BEGIN:VEVENT")
		line("UID:" + escapeText(e.UID))
		line("DTSTAMP:" + ts)
		line("DTSTART;VALUE=DATE:" + day.Format("20060102"))
		line("DTEND;VALUE=DATE:" + day.AddDate(0, 0, 1).Format("20060102"))
		line("SUMMARY:" + escapeText(e.Summary))
		if e.Detail != "" {
			line("DESCRIPTION:" + escapeText(e.Detail))
		}
		line("TRANSP:TRANSPARENT")
		line("END:VEVENT")
	}
	line("END:VCALENDAR")
	_, err := io.WriteString(w, b.String())
	return err
}

func escapeText(s string) string {
	r := strings.NewReplacer(`\`, `\\`, ";", `\;`, ",", `\,`, "\r\n", `\n`, "\n", `\n`, "\r", `\n`)
	return r.Replace(s)
}

// fold splits a content line into chunks of at most 75 octets without
// breaking a UTF-8 sequence; continuation lines start with a space.
func fold(s string) string {
	const limit = 75
	var b strings.Builder
	first := true
	for len(s) > 0 {
		max := limit
		if !first {
			max = limit - 1 // the leading space counts
		}
		n := len(s)
		if n > max {
			n = max
			for n > 0 && !utf8.RuneStart(s[n]) {
				n--
			}
		}
		if !first {
			b.WriteByte(' ')
		}
		b.WriteString(s[:n])
		b.WriteString("\r\n")
		s = s[n:]
		first = false
	}
	return b.String()
}
