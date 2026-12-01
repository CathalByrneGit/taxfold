package pdf

import (
	"bytes"
	"errors"
	"strconv"
)

// lexer reads PDF values: numbers, names, strings, arrays, dictionaries,
// references, booleans and null.
type lexer struct {
	data  []byte
	pos   int
	depth int
}

const maxNesting = 64

func isSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == '\f' || c == 0
}

func isDelim(c byte) bool { return bytes.IndexByte([]byte("()<>[]{}/%"), c) >= 0 }

func (l *lexer) skip() {
	for l.pos < len(l.data) {
		c := l.data[l.pos]
		switch {
		case isSpace(c):
			l.pos++
		case c == '%':
			for l.pos < len(l.data) && l.data[l.pos] != '\n' && l.data[l.pos] != '\r' {
				l.pos++
			}
		default:
			return
		}
	}
}

// keyword consumes kw if it is next.
func (l *lexer) keyword(kw string) bool {
	l.skip()
	if bytes.HasPrefix(l.data[l.pos:], []byte(kw)) {
		end := l.pos + len(kw)
		if end == len(l.data) || isSpace(l.data[end]) || isDelim(l.data[end]) {
			l.pos = end
			return true
		}
	}
	return false
}

// streamStart returns the offset after "stream" and its end-of-line.
func (l *lexer) streamStart() int {
	p := l.pos
	if p < len(l.data) && l.data[p] == '\r' {
		p++
	}
	if p < len(l.data) && l.data[p] == '\n' {
		p++
	}
	return p
}

var errSyntax = errors.New("pdf syntax")

func (l *lexer) token() []byte {
	start := l.pos
	for l.pos < len(l.data) && !isSpace(l.data[l.pos]) && !isDelim(l.data[l.pos]) {
		l.pos++
	}
	return l.data[start:l.pos]
}

func (l *lexer) value() (any, error) {
	l.skip()
	if l.pos >= len(l.data) {
		return nil, errSyntax
	}
	if l.depth > maxNesting {
		return nil, errSyntax
	}
	switch c := l.data[l.pos]; {
	case c == '/':
		l.pos++
		return name(unescapeName(l.token())), nil
	case c == '(':
		return l.literal()
	case c == '<' && l.pos+1 < len(l.data) && l.data[l.pos+1] == '<':
		l.pos += 2
		l.depth++
		defer func() { l.depth-- }()
		d := map[string]any{}
		for {
			l.skip()
			if bytes.HasPrefix(l.data[l.pos:], []byte(">>")) {
				l.pos += 2
				return d, nil
			}
			k, err := l.value()
			if err != nil {
				return nil, err
			}
			kn, ok := k.(name)
			if !ok {
				return nil, errSyntax
			}
			v, err := l.value()
			if err != nil {
				return nil, err
			}
			d[string(kn)] = v
		}
	case c == '<':
		end := bytes.IndexByte(l.data[l.pos:], '>')
		if end < 0 {
			return nil, errSyntax
		}
		s := l.data[l.pos+1 : l.pos+end]
		l.pos += end + 1
		return string(hexString(s)), nil
	case c == '[':
		l.pos++
		l.depth++
		defer func() { l.depth-- }()
		arr := []any{}
		for {
			l.skip()
			if l.pos < len(l.data) && l.data[l.pos] == ']' {
				l.pos++
				return arr, nil
			}
			v, err := l.value()
			if err != nil {
				return nil, err
			}
			arr = append(arr, v)
		}
	case c == '+' || c == '-' || c == '.' || (c >= '0' && c <= '9'):
		tok := string(l.token())
		if n, err := strconv.Atoi(tok); err == nil {
			// "N G R" is a reference.
			save := l.pos
			l.skip()
			gtok := l.token()
			if g, err := strconv.Atoi(string(gtok)); err == nil && len(gtok) > 0 && l.keyword("R") {
				return ref{n, g}, nil
			}
			l.pos = save
			return n, nil
		}
		if f, err := strconv.ParseFloat(tok, 64); err == nil {
			return f, nil
		}
		return nil, errSyntax
	default:
		tok := string(l.token())
		switch tok {
		case "true":
			return true, nil
		case "false":
			return false, nil
		case "null":
			return nil, nil
		case "":
			l.pos++
			return nil, errSyntax
		}
		return name(tok), nil // a bare keyword; callers ignore it
	}
}

func (l *lexer) literal() (any, error) {
	l.pos++ // (
	var b []byte
	depth := 1
	for l.pos < len(l.data) {
		c := l.data[l.pos]
		l.pos++
		switch c {
		case '\\':
			if l.pos < len(l.data) {
				b = append(b, l.data[l.pos])
				l.pos++
			}
		case '(':
			depth++
			b = append(b, c)
		case ')':
			if depth--; depth == 0 {
				return string(b), nil
			}
			b = append(b, c)
		default:
			b = append(b, c)
		}
	}
	return nil, errSyntax
}

func hexString(s []byte) []byte {
	var digits []byte
	for _, c := range s {
		if !isSpace(c) {
			digits = append(digits, c)
		}
	}
	if len(digits)%2 == 1 {
		digits = append(digits, '0')
	}
	out := make([]byte, 0, len(digits)/2)
	for i := 0; i+1 < len(digits); i += 2 {
		v, err := strconv.ParseUint(string(digits[i:i+2]), 16, 8)
		if err != nil {
			return out
		}
		out = append(out, byte(v))
	}
	return out
}

func unescapeName(t []byte) string {
	if bytes.IndexByte(t, '#') < 0 {
		return string(t)
	}
	var b []byte
	for i := 0; i < len(t); i++ {
		if t[i] == '#' && i+2 < len(t) {
			if v, err := strconv.ParseUint(string(t[i+1:i+3]), 16, 8); err == nil {
				b = append(b, byte(v))
				i += 2
				continue
			}
		}
		b = append(b, t[i])
	}
	return string(b)
}
