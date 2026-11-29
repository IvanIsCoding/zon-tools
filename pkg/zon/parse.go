package zon

import (
	"bytes"
	"strings"
	"unicode/utf8"
)

// Parse reads exactly one ZON value, including surrounding whitespace and comments.
func Parse(src []byte) (Value, error) {
	source := string(src)
	var offsets []int
	for pos, r := range source {
		if r == utf8.RuneError {
			_, n := utf8.DecodeRuneInString(source[pos:])
			if n == 1 {
				return Value{}, diagnostic(src, pos, "invalid UTF-8 in source")
			}
		}
		offsets = append(offsets, pos)
	}
	offsets = append(offsets, len(src))
	p := parser{Buffer: source}
	p.Init()
	if err := p.Parse(); err != nil {
		return Value{}, diagnostic(src, offsets[err.(*parseError).max.end], "expected a ZON value, delimiter, or end of input")
	}
	// PEG tokens are in postorder. Each completed aggregate consumes the
	// contiguous suffix of children whose spans fall inside its braces.
	var values []Field
	var names []Field
	var lines []string
	var number string
	var completed Value
	for _, tok := range p.tree {
		span := Span{offsets[tok.begin], offsets[tok.end]}
		raw := source[span.Start:span.End]
		var err error
		switch tok.pegRule {
		case ruleName:
			name := raw
			if raw[0] == '@' {
				name, err = unquote(raw[1:])
				if err == nil && (name == "" || strings.IndexByte(name, 0) >= 0) {
					err = errName
				}
			} else if reserved(name) {
				err = errName
			}
			names = append(names, Field{Name: name, NameSpan: span})
		case ruleEnum:
			completed = Value{Kind: Enum, Text: names[len(names)-1].Name}
			names = names[:len(names)-1]
		case ruleField:
			i := len(values) - 1
			values[i].Name, values[i].NameSpan = names[len(names)-1].Name, names[len(names)-1].NameSpan
			names = names[:len(names)-1]
		case ruleAggregate:
			start := len(values)
			for start > 0 && values[start-1].Value.Span.Start > span.Start {
				start--
			}
			children := values[start:]
			completed = Value{Kind: Empty}
			if len(children) > 0 && children[0].Name != "" {
				completed.Kind = Object
				seen := make(map[string]bool, len(children))
				for _, f := range children {
					if seen[f.Name] {
						return Value{}, diagnostic(src, f.NameSpan.Start, "duplicate field "+f.Name)
					}
					seen[f.Name] = true
				}
				completed.Fields = append([]Field(nil), children...)
			} else if len(children) > 0 {
				completed.Kind = Array
				for _, item := range children {
					completed.Elements = append(completed.Elements, item.Value)
				}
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
			completed.Span = span
			values = append(values, Field{Value: completed})
		}
		if err != nil {
			return Value{}, diagnostic(src, span.Start, err.Error())
		}
	}
	return values[0].Value, nil
}

func diagnostic(src []byte, offset int, message string) error {
	prefix := src[:offset]
	return &ParseError{Offset: offset, Line: 1 + bytes.Count(prefix, []byte{'\n'}), Column: offset - bytes.LastIndexByte(prefix, '\n'), Message: message}
}
