package zonlib

//go:generate go run ../grammar/gen.go -peg "$PEG"

import (
	"bytes"
	"errors"
	"strings"
	"unicode/utf8"
)

// Parse reads exactly one ZON value, including surrounding whitespace and comments.
func Parse(src []byte) (Value, error) {
	return parse(src, nil)
}

func parse(src []byte, doc *Document) (Value, error) {
	source := string(src)
	if doc != nil {
		doc.Source = source
	}
	offsets, err := runeOffsets(src, source)
	if err != nil {
		return Value{}, err
	}
	p := parser{Buffer: source}
	p.Init()
	if err := p.Parse(); err != nil {
		offset := 0
		var pe *parseError
		if errors.As(err, &pe) {
			offset = offsets[pe.max.end]
		}
		return Value{}, diagnostic(src, offset, "expected a ZON value, delimiter, or end of input")
	}
	return reduceTree(src, source, offsets, p.tree, doc)
}

// runeOffsets validates UTF-8 and maps each rune index in source to its byte offset.
func runeOffsets(src []byte, source string) ([]int, error) {
	var offsets []int
	for pos, r := range source {
		if r == utf8.RuneError {
			_, n := utf8.DecodeRuneInString(source[pos:])
			if n == 1 {
				return nil, diagnostic(src, pos, "invalid UTF-8 in source")
			}
		}
		offsets = append(offsets, pos)
	}
	return append(offsets, len(src)), nil
}

type parsedName struct {
	text string
	span Span
}

// reduceTree folds the PEG parser's postorder token stream into a root Value.
// Each completed aggregate consumes the contiguous suffix of children whose
// spans fall inside its braces.
func reduceTree(src []byte, source string, offsets []int, tree []token32, doc *Document) (Value, error) {
	var values []Field
	var names []parsedName
	var lines []string
	var number string
	var completed Value

	for _, tok := range tree {
		span := Span{offsets[tok.begin], offsets[tok.end]}
		raw := source[span.Start:span.End]
		var err error
		switch tok.pegRule {
		case ruleComment:
			if doc != nil {
				doc.Comments = append(doc.Comments, span)
			}
		case ruleName:
			var name string
			name, err = parseName(raw)
			names = append(names, parsedName{text: name, span: span})
		case ruleEnum:
			completed = Value{Kind: Enum, Text: names[len(names)-1].text}
			names = names[:len(names)-1]
		case ruleField:
			lastName := names[len(names)-1]
			names = names[:len(names)-1]
			i := len(values) - 1
			values[i].Name, values[i].Span, values[i].NameSpan = lastName.text, span, lastName.span
		case ruleAggregate:
			start := len(values)
			for start > 0 && values[start-1].Value.Span.Start > span.Start {
				start--
			}
			completed, err = reduceAggregate(src, values[start:])
			if err != nil {
				return Value{}, err
			}
			values = values[:start]
		case ruleLine:
			lines = append(lines, raw[2:])
		case ruleLines:
			completed = Value{Kind: String, Text: strings.Join(lines, "\n")}
			lines = lines[:0]
		case ruleNumber, ruleInfinity:
			number = raw
		case ruleValue:
			switch raw[0] {
			case '.', '\\': // Aggregate, enum, or multiline string already reduced.
			case '"':
				completed = Value{Kind: String}
				completed.Text, err = unquote(raw)
			case '\'':
				completed = Value{Kind: Character}
				completed.Char, err = character(raw)
			default:
				completed, err = scalar(raw, number)
			}
			number = ""
			completed.Span = span
			values = append(values, Field{Value: completed})
		}
		if err != nil {
			return Value{}, diagnostic(src, span.Start, err.Error())
		}
	}
	return values[0].Value, nil
}

// ValidName reports whether s is a non-empty decoded ZON identifier or field name.
func ValidName(s string) bool { return s != "" && strings.IndexByte(s, 0) < 0 }

func parseName(raw string) (string, error) {
	if raw[0] == '@' {
		name, err := unquote(raw[1:])
		if err != nil {
			return "", err
		}
		if !ValidName(name) {
			return "", errName
		}
		return name, nil
	}
	if reserved(raw) {
		return "", errName
	}
	return raw, nil
}

func reduceAggregate(src []byte, children []Field) (Value, error) {
	if len(children) == 0 {
		return Value{Kind: Empty}, nil
	}
	// The grammar forbids mixing named fields and positional items, and
	// parseName rejects empty field names, so checking the first child suffices.
	if children[0].Name != "" {
		seen := make(map[string]bool, len(children))
		for _, f := range children {
			if seen[f.Name] {
				return Value{}, diagnostic(src, f.NameSpan.Start, "duplicate field "+f.Name)
			}
			seen[f.Name] = true
		}
		return Value{Kind: Object, Fields: append([]Field(nil), children...)}, nil
	}
	var elements []Value
	for _, item := range children {
		elements = append(elements, item.Value)
	}
	return Value{Kind: Array, Elements: elements}, nil
}

func diagnostic(src []byte, offset int, message string) error {
	prefix := src[:offset]
	// When no newline precedes offset, LastIndexByte returns -1, yielding the 1-based column offset+1.
	return &ParseError{
		Offset:  offset,
		Line:    1 + bytes.Count(prefix, []byte{'\n'}),
		Column:  offset - bytes.LastIndexByte(prefix, '\n'),
		Message: message,
	}
}
