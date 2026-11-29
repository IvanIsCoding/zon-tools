package zon

import (
	"errors"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

var (
	errName      = errors.New("invalid identifier")
	errEscape    = errors.New("invalid escape sequence")
	errCharacter = errors.New("expected one character")
	errNumber    = errors.New("invalid number literal")
)

func reserved(s string) bool {
	switch s {
	case "addrspace", "align", "allowzero", "and", "anyframe", "anytype", "asm", "bitpack", "break", "callconv", "catch", "comptime", "const", "continue", "defer", "else", "enum", "errdefer", "error", "export", "extern", "fn", "for", "if", "inline", "noalias", "noinline", "nosuspend", "opaque", "or", "orelse", "pub", "resume", "return", "linksection", "struct", "suspend", "switch", "test", "threadlocal", "try", "union", "unreachable", "var", "volatile", "while":
		return true
	}
	return false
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
		if len(s) >= 4 {
			n, err := strconv.ParseUint(s[2:4], 16, 8)
			if err == nil {
				return string([]byte{byte(n)}), 4, nil
			}
		}
	case 'u':
		if len(s) < 5 || s[2] != '{' {
			break
		}
		end := strings.IndexByte(s, '}')
		if end < 4 {
			break
		}
		n, err := strconv.ParseUint(s[3:end], 16, 32)
		if err == nil && utf8.ValidRune(rune(n)) {
			return string(rune(n)), end + 1, nil
		}
	}
	return "", 0, errEscape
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
	part, n, err := unit(s)
	if err != nil {
		return 0, err
	}
	if n != len(s) {
		return 0, errCharacter
	}
	if len(part) == 1 {
		return rune(part[0]), nil
	}
	r, _ := utf8.DecodeRuneInString(part)
	return r, nil
}

const decDigits = "[0-9](_?[0-9])*"
const hexDigits = "[0-9a-fA-F](_?[0-9a-fA-F])*"
const decimal = "(0|[1-9](_?[0-9])*)"

var decimalFloat = regexp.MustCompile("^" + decimal + "(\\." + decDigits + "([eE][+-]?" + decDigits + ")?|[eE][+-]?" + decDigits + ")$")
var hexFloat = regexp.MustCompile("^0x" + hexDigits + "(\\." + hexDigits + "([pP][+-]?" + decDigits + ")?|[pP][+-]?" + decDigits + ")$")
var integer = regexp.MustCompile("^(" + decimal + "|0x" + hexDigits + "|0o[0-7](_?[0-7])*|0b[01](_?[01])*)$")

func scalar(raw, number string) (Value, error) {
	switch raw {
	case "true", "false":
		return Value{Kind: Boolean, Bool: raw == "true"}, nil
	case "null":
		return Value{Kind: Null}, nil
	case "nan", "inf":
		return Value{Kind: Float, Text: raw}, nil
	}
	if raw[0] == '-' {
		if number == "inf" {
			return Value{Kind: Float, Text: "-inf"}, nil
		}
	} else if raw[0] < '0' || raw[0] > '9' {
		return Value{}, errors.New("unknown ZON literal")
	}
	if integer.MatchString(number) {
		n, ok := new(big.Int).SetString(number, 0)
		if !ok {
			return Value{}, errNumber
		}
		if raw[0] == '-' {
			if n.Sign() == 0 {
				return Value{}, errors.New("ambiguous negative integer zero")
			}
			n.Neg(n)
		}
		return Value{Kind: Integer, Int: n}, nil
	}
	if decimalFloat.MatchString(number) || hexFloat.MatchString(number) {
		if raw[0] == '-' {
			number = "-" + number
		}
		return Value{Kind: Float, Text: number}, nil
	}
	return Value{}, errNumber
}
