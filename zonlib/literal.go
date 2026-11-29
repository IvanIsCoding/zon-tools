package zonlib

import (
	"errors"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

var (
	errName           = errors.New("invalid identifier")
	errEscape         = errors.New("invalid escape sequence")
	errCharacter      = errors.New("expected one character")
	errNumber         = errors.New("invalid number literal")
	errUnknownLiteral = errors.New("unknown ZON literal")
	errNegativeZero   = errors.New("ambiguous negative integer zero")
)

var reservedKeywords = []string{
	"addrspace", "align", "allowzero", "and", "anyframe", "anytype", "asm",
	"bitpack", "break", "callconv", "catch", "comptime", "const", "continue",
	"defer", "else", "enum", "errdefer", "error", "export", "extern", "fn",
	"for", "if", "inline", "linksection", "noalias", "noinline", "nosuspend",
	"opaque", "or", "orelse", "pub", "resume", "return", "struct", "suspend",
	"switch", "test", "threadlocal", "try", "union", "unreachable", "var",
	"volatile", "while",
}

func reserved(s string) bool {
	return slices.Contains(reservedKeywords, s)
}

// unit consumes one source character or Zig escape and returns its byte payload.
func unit(s string) (string, int, error) {
	if s[0] != '\\' {
		_, n := utf8.DecodeRuneInString(s)
		return s[:n], n, nil
	}
	if len(s) < 2 {
		return "", 0, errEscape
	}
	switch s[1] {
	case 'n':
		return "\n", 2, nil
	case 'r':
		return "\r", 2, nil
	case 't':
		return "\t", 2, nil
	case '\\', '\'', '"':
		return s[1:2], 2, nil
	case 'x':
		return parseHexEscape(s)
	case 'u':
		return parseUnicodeEscape(s)
	default:
		return "", 0, errEscape
	}
}

func parseHexEscape(s string) (string, int, error) {
	if len(s) < 4 {
		return "", 0, errEscape
	}
	n, err := strconv.ParseUint(s[2:4], 16, 8)
	if err != nil {
		return "", 0, errEscape
	}
	return string([]byte{byte(n)}), 4, nil
}

func parseUnicodeCodePoint(s string) (rune, int, error) {
	if len(s) < 5 || s[2] != '{' {
		return 0, 0, errEscape
	}
	end := strings.IndexByte(s, '}')
	if end < 4 {
		return 0, 0, errEscape
	}
	n, err := strconv.ParseUint(s[3:end], 16, 32)
	if err != nil || n > utf8.MaxRune {
		return 0, 0, errEscape
	}
	return rune(n), end + 1, nil
}

func parseUnicodeEscape(s string) (string, int, error) {
	r, n, err := parseUnicodeCodePoint(s)
	if err != nil || !utf8.ValidRune(r) {
		return "", 0, errEscape
	}
	return string(r), n, nil
}

func unquote(raw string) (string, error) {
	var out strings.Builder
	for s := raw[1 : len(raw)-1]; len(s) > 0; {
		part, n, err := unit(s)
		if err != nil {
			return "", err
		}
		out.WriteString(part)
		s = s[n:]
	}
	return out.String(), nil
}

func character(raw string) (rune, error) {
	s := raw[1 : len(raw)-1]
	if len(s) == 0 {
		return 0, errCharacter
	}
	// Character literals hold any 21-bit Unicode code point (0..0x10ffff),
	// including surrogates, matching Zig's ZON parser. Decode \u{...} directly
	// because Go's string(rune) replaces surrogates with U+FFFD.
	if strings.HasPrefix(s, `\u`) {
		r, n, err := parseUnicodeCodePoint(s)
		if err != nil {
			return 0, err
		}
		if n != len(s) {
			return 0, errCharacter
		}
		return r, nil
	}
	part, n, err := unit(s)
	if err != nil {
		return 0, err
	}
	if n != len(s) {
		return 0, errCharacter
	}
	// A single-byte payload may come from a raw \x80-\xff escape, which is not
	// valid UTF-8 and must be converted directly rather than decoded as UTF-8.
	if len(part) == 1 {
		return rune(part[0]), nil
	}
	r, _ := utf8.DecodeRuneInString(part)
	return r, nil
}

const (
	decDigits = `[0-9](_?[0-9])*`
	hexDigits = `[0-9a-fA-F](_?[0-9a-fA-F])*`
	decimal   = `(0|[1-9](_?[0-9])*)`
	decExp    = `[eE][+-]?` + decDigits
	hexExp    = `[pP][+-]?` + decDigits
)

var (
	decimalFloat = regexp.MustCompile(`^` + decimal + `(\.` + decDigits + `(` + decExp + `)?|` + decExp + `)$`)
	hexFloat     = regexp.MustCompile(`^0x` + hexDigits + `(\.` + hexDigits + `(` + hexExp + `)?|` + hexExp + `)$`)
	integer      = regexp.MustCompile(`^(` + decimal + `|0x` + hexDigits + `|0o[0-7](_?[0-7])*|0b[01](_?[01])*)$`)
)

func scalar(raw, number string) (Value, error) {
	switch raw {
	case "true", "false":
		return Value{Kind: Boolean, Bool: raw == "true"}, nil
	case "null":
		return Value{Kind: Null}, nil
	case "nan", "inf":
		return Value{Kind: Float, Text: raw}, nil
	}
	neg := raw[0] == '-'
	if neg {
		if number == "inf" {
			return Value{Kind: Float, Text: "-inf"}, nil
		}
	} else if raw[0] < '0' || raw[0] > '9' {
		return Value{}, errUnknownLiteral
	}
	if integer.MatchString(number) {
		n, ok := new(big.Int).SetString(number, 0)
		if !ok {
			return Value{}, errNumber
		}
		if neg {
			if n.Sign() == 0 {
				return Value{}, errNegativeZero
			}
			n.Neg(n)
		}
		return Value{Kind: Integer, Int: n}, nil
	}
	if decimalFloat.MatchString(number) || hexFloat.MatchString(number) {
		if neg {
			number = "-" + number
		}
		return Value{Kind: Float, Text: number}, nil
	}
	return Value{}, errNumber
}
