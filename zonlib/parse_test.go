package zonlib_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/IvanIsCoding/zon-tools/internal/testcorpus"
	zon "github.com/IvanIsCoding/zon-tools/zonlib"
)

func parse(t *testing.T, src string) zon.Value {
	t.Helper()
	v, err := zon.Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestLiterals(t *testing.T) {
	src := "\ufeff.{ // values\r\n null, false, true, .blue, .{}, 0b11, - 0o7, 0xFF_FF, 1e+23, -0.0, 0x1.fp-3, nan, inf, - // comment\n inf, 'a', '\\xff', 'λ', \"\\n\\r\\t\\\\'\\\"\", \"\\x00\\xff\\u{a}\\u{10ffff}\\u{1f600}\",\n\\\\first\r\n \\\\second\n,\n\\\\third\n,}"
	values := parse(t, src).Elements

	type expectation struct {
		kind zon.Kind
		bool bool
		int  int64
		text string
		char rune
	}
	want := []expectation{
		{kind: zon.Null},
		{kind: zon.Boolean, bool: false},
		{kind: zon.Boolean, bool: true},
		{kind: zon.Enum, text: "blue"},
		{kind: zon.Empty},
		{kind: zon.Integer, int: 3},
		{kind: zon.Integer, int: -7},
		{kind: zon.Integer, int: 65535},
		{kind: zon.Float, text: "1e+23"},
		{kind: zon.Float, text: "-0.0"},
		{kind: zon.Float, text: "0x1.fp-3"},
		{kind: zon.Float, text: "nan"},
		{kind: zon.Float, text: "inf"},
		{kind: zon.Float, text: "-inf"},
		{kind: zon.Character, char: 'a'},
		{kind: zon.Character, char: 0xff},
		{kind: zon.Character, char: 'λ'},
		{kind: zon.String, text: "\n\r\t\\'\""},
		{kind: zon.String, text: "\x00\xff\n\U0010ffff😀"},
		{kind: zon.String, text: "first\nsecond"},
		{kind: zon.String, text: "third"},
	}
	if len(values) != len(want) {
		t.Fatalf("got %d values, want %d", len(values), len(want))
	}
	for i, w := range want {
		v := values[i]
		if v.Kind != w.kind {
			t.Errorf("[%d] kind = %s, want %s", i, v.Kind, w.kind)
			continue
		}
		switch w.kind {
		case zon.Boolean:
			if v.Bool != w.bool {
				t.Errorf("[%d] bool = %v, want %v", i, v.Bool, w.bool)
			}
		case zon.Integer:
			if v.Int == nil || v.Int.Int64() != w.int {
				t.Errorf("[%d] int = %v, want %d", i, v.Int, w.int)
			}
		case zon.Float, zon.String, zon.Enum:
			if v.Text != w.text {
				t.Errorf("[%d] text = %q, want %q", i, v.Text, w.text)
			}
		case zon.Character:
			if v.Char != w.char {
				t.Errorf("[%d] char = %q, want %q", i, v.Char, w.char)
			}
		}
	}
}

func TestErrors(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{"empty", ""},
		{"trailing value", "1 2"},
		{"leading zero", "01"},
		{"empty hex", "0x"},
		{"trailing underscore", "1_"},
		{"invalid binary digit", "0b12"},
		{"bare exponent", "1e"},
		{"underscore after base", "0x_1"},
		{"hex infinity", "-0xinf"},
		{"tab in comment", "//\t1\n1"},
		{"tab in multiline string", "\\\\a\tb\n"},
		{"raw tab in string", "\"a\tb\""},
		{"raw tab in char", "'\t'"},
		{"doc comment", "/// doc\n1"},
		{"container doc comment", "//! doc\n1"},
		{"incomplete exponent", "9e+"},
		{"double underscore", "1__0"},
		{"negative integer zero", "-0"},
		{"negative nan", "-nan"},
		{"empty character literal", "''"},
		{"multi-char literal", "'ab'"},
		{"bad escape in character literal", `'\q'`},
		{"unknown escape", `"\q"`},
		{"short hex escape", `"\x1"`},
		{"invalid hex escape", `"\xzz"`},
		{"unicode escape without braces", `"\u1234"`},
		{"empty unicode escape", `"\u{}"`},
		{"surrogate unicode escape", `"\u{d800}"`},
		{"out of range unicode escape", `"\u{110000}"`},
		{"out of range char unicode escape", `'\u{110000}'`},
		{"invalid char unicode escape", `'\u{zzzz}'`},
		{"trailing char after unicode escape", `'\u{d800}x'`},
		{"unknown bare identifier", "foo"},
		{"bare undefined", "undefined"},
		{"function call", "foo()"},
		{"grouped expression", "(true)"},
		{"reserved keyword enum", ".if"},
		{"reserved keyword field", ".{ .if = 1 }"},
		{"empty quoted identifier", ` .@"" `},
		{"nul in quoted identifier", `.@"\x00"`},
		{"bad escape in quoted identifier", `.@"\q"`},
		{"mixed object and array", ".{.a=1,2}"},
		{"double comma", ".{1,,}"},
		{"unclosed aggregate", ".{.a=1"},
		{"invalid utf-8", string([]byte{255})},
		{"invalid utf-8 in string", string([]byte{'"', 0xff, '"'})},
		{"invalid utf-8 in comment", string([]byte{'/', '/', ' ', 0xff, '\n', '1'})},
		{"excessive nesting", strings.Repeat(".{", 1200) + "0" + strings.Repeat("}", 1200)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var e *zon.ParseError
			if _, err := zon.Parse([]byte(tc.src)); !errors.As(err, &e) {
				t.Errorf("wanted *zon.ParseError for %.40q, got %v", tc.src, err)
			}
		})
	}

	const dup = ".{.a=\"λ\",\n .@\"\\x61\"=2}"
	var e *zon.ParseError
	_, err := zon.Parse([]byte(dup))
	if !errors.As(err, &e) || e.Offset != strings.Index(dup, "@") || e.Line != 2 || e.Column != 3 {
		t.Fatal(err)
	}
	if got, want := e.Error(), "zon:2:3: duplicate field a"; got != want {
		t.Fatalf("Error() = %q, want %q", got, want)
	}

	var syn *zon.ParseError
	if _, err := zon.Parse([]byte(".{\n  @\n}")); !errors.As(err, &syn) || syn.Line != 2 || syn.Column != 3 {
		t.Fatalf("syntax error = %v, want line 2 col 3", err)
	}
}

func TestFormat(t *testing.T) {
	s := zon.Value{Kind: zon.String, Text: " \x1f~\x7f\ufffd"}
	if got, want := zon.Format(s), `" \x1f~\x7f`+"\ufffd"+`"`; got != want {
		t.Fatalf("Format(string) = %q, want %q", got, want)
	}
	nested := parse(t, `.{ .a = .{ .b = 1 } }`)
	want := ".{\n    .a = .{\n        .b = 1,\n    },\n}"
	if got := zon.Format(nested); got != want {
		t.Fatalf("Format(nested) = %q, want %q", got, want)
	}
}

func TestLookup(t *testing.T) {
	v := parse(t, `.{ .name = .toolbox, .version = "1.2.0" }`)
	got, ok := v.Lookup("name")
	if !ok || got.Kind != zon.Enum || got.Text != "toolbox" {
		t.Fatalf("Lookup(name) = %+v, %v", got, ok)
	}
	if _, ok := v.Lookup("missing"); ok {
		t.Fatal("Lookup(missing) unexpectedly succeeded")
	}
}

func FuzzParse(f *testing.F) {
	for _, s := range []string{"", ".{.foo=.{1,2}}", `"\xFF"`, "λ"} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, src []byte) {
		v, err := zon.Parse(src)
		if err == nil {
			checkValueInvariants(t, v, zon.Span{Start: 0, End: len(src)})
		}
	})
}

func checkValueInvariants(t *testing.T, v zon.Value, bounds zon.Span) {
	t.Helper()
	if v.Span.Start < bounds.Start || v.Span.End > bounds.End || v.Span.End <= v.Span.Start {
		t.Fatalf("invalid span %+v outside bounds %+v", v.Span, bounds)
	}
	if v.Kind == zon.Integer && v.Int == nil {
		t.Fatalf("integer value with nil Int at %+v", v.Span)
	}
	for _, elem := range v.Elements {
		checkValueInvariants(t, elem, v.Span)
	}
	seen := make(map[string]bool, len(v.Fields))
	for _, f := range v.Fields {
		if f.NameSpan.Start < v.Span.Start || f.NameSpan.End > v.Span.End || f.NameSpan.End <= f.NameSpan.Start {
			t.Fatalf("invalid field name span %+v outside %+v", f.NameSpan, v.Span)
		}
		if seen[f.Name] {
			t.Fatalf("duplicate field %q in %+v", f.Name, v.Span)
		}
		seen[f.Name] = true
		checkValueInvariants(t, f.Value, v.Span)
	}
}

func TestConformanceCorpus(t *testing.T) {
	testcorpus.Run(t, "../testdata", func(t *testing.T, src []byte, valid bool) {
		_, err := zon.Parse(src)
		if (err == nil) != valid {
			t.Fatalf("want valid=%t, parse error=%v", valid, err)
		}
	})
}
