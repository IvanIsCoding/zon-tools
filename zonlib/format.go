package zonlib

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

var identifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z_0-9]*$`)

// FormatName returns a ZON identifier for a valid decoded field or enum name.
func FormatName(s string) string {
	if identifier.MatchString(s) && !reserved(s) {
		return s
	}
	return "@" + quote(s, '"')
}

func quote(s string, delim byte) string {
	var b strings.Builder
	b.WriteByte(delim)
	for len(s) > 0 {
		r, n := utf8.DecodeRuneInString(s)
		switch {
		case r == utf8.RuneError && n == 1, r < 32, r == 127:
			fmt.Fprintf(&b, `\x%02x`, s[0])
		case r == rune(delim) || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		default:
			b.WriteRune(r)
		}
		s = s[n:]
	}
	b.WriteByte(delim)
	return b.String()
}

// Format renders a parsed value as deterministic, comment-free ZON.
func Format(v Value) string {
	var b strings.Builder
	format(&b, v, 0)
	return b.String()
}

func format(b *strings.Builder, v Value, depth int) {
	switch v.Kind {
	case Empty:
		b.WriteString(".{}")
	case Null:
		b.WriteString("null")
	case Integer:
		b.WriteString(v.Int.String())
	case Float:
		b.WriteString(v.Text)
	case String:
		b.WriteString(quote(v.Text, '"'))
	case Character:
		if !utf8.ValidRune(v.Char) {
			fmt.Fprintf(b, `'\u{%x}'`, v.Char)
		} else {
			b.WriteString(quote(string(v.Char), '\''))
		}
	case Enum:
		b.WriteString("." + FormatName(v.Text))
	case Boolean:
		b.WriteString(strconv.FormatBool(v.Bool))
	case Array:
		b.WriteString(".{ ")
		for i, item := range v.Elements {
			if i > 0 {
				b.WriteString(", ")
			}
			format(b, item, depth)
		}
		b.WriteString(" }")
	case Object:
		b.WriteString(".{\n")
		for _, f := range v.Fields {
			b.WriteString(strings.Repeat("    ", depth+1) + "." + FormatName(f.Name) + " = ")
			format(b, f.Value, depth+1)
			b.WriteString(",\n")
		}
		b.WriteString(strings.Repeat("    ", depth) + "}")
	}
}
