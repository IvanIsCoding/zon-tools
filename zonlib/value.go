// Package zonlib parses Zig Object Notation.
package zonlib

import (
	"fmt"
	"math/big"
)

// Kind identifies the active payload of a Value.
type Kind string

const (
	Null      Kind = "null"
	Boolean   Kind = "bool"
	Integer   Kind = "integer"
	Float     Kind = "float"
	String    Kind = "string"
	Character Kind = "character"
	Enum      Kind = "enum"
	// Empty represents `.{}`, which ZON does not distinguish between an empty
	// object and an empty array without a target type.
	Empty  Kind = "empty"
	Array  Kind = "array"
	Object Kind = "object"
)

// Span is a half-open byte range in the original input.
type Span struct{ Start, End int }

// Field is a single named entry in an Object, preserving its decoded name and spans.
type Field struct {
	Name     string
	Span     Span
	NameSpan Span
	Value    Value
}

// Value owns its data. Text holds decoded bytes for String and Enum, and the
// original signed numeric spelling (without intervening trivia) for Float.
type Value struct {
	Kind     Kind
	Span     Span
	Bool     bool
	Int      *big.Int
	Text     string
	Char     rune
	Elements []Value
	Fields   []Field
}

// Lookup finds a field by decoded name.
func (v Value) Lookup(name string) (Value, bool) {
	for _, f := range v.Fields {
		if f.Name == name {
			return f.Value, true
		}
	}
	return Value{}, false
}

// ParseError describes a zero-based byte offset and one-based line and byte column.
type ParseError struct {
	Offset, Line, Column int
	Message              string
}

func (e *ParseError) Error() string {
	return fmt.Sprintf("zon:%d:%d: %s", e.Line, e.Column, e.Message)
}
