package zonlib_test

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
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
	src := "\ufeff.{ // values\r\n null, false, true, .blue, .{}, 0b11, - 0o7, 0xFF_FF, 1e+23, -0.0, 0x1.fp-3, nan, inf, - // comment\n inf, 'a', '\\xff', 'λ', \"\\n\\r\\t\\\\'\\\"\", \"\\x00\\xff\\u{1f600}\",\n\\\\first\r\n \\\\second\n,}"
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
		{kind: zon.String, text: "\x00\xff😀"},
		{kind: zon.String, text: "first\nsecond"},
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
}

func readManifest(t *testing.T, dir string) zon.Value {
	t.Helper()
	src, err := os.ReadFile(filepath.Join(dir, "build.zig.zon"))
	if err != nil {
		t.Fatal(err)
	}
	v, err := zon.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func field(t *testing.T, object zon.Value, key string, kind zon.Kind) zon.Value {
	t.Helper()
	v, ok := object.Lookup(key)
	if !ok || v.Kind != kind {
		t.Fatalf("lookup %q: found=%v kind=%q, want %q", key, ok, v.Kind, kind)
	}
	return v
}

func TestManifestConsumer(t *testing.T) {
	base := filepath.Join("../testdata", "valid", "manifests")
	root := filepath.Join(base, "toolbox")
	app := readManifest(t, root)
	if field(t, app, "name", zon.Enum).Text != "toolbox" ||
		field(t, app, "version", zon.String).Text != "1.2.0" ||
		field(t, app, "minimum_zig_version", zon.String).Text != "0.17.1" {
		t.Fatal("unexpected package metadata")
	}
	var paths []string
	for _, v := range field(t, app, "paths", zon.Array).Elements {
		if v.Kind != zon.String {
			t.Fatal(v)
		}
		paths = append(paths, v.Text)
	}
	if !reflect.DeepEqual(paths, []string{"build.zig", "build.zig.zon", "src", "vendor/local assets", "LICENSE"}) {
		t.Fatal(paths)
	}
	deps := field(t, app, "dependencies", zon.Object)
	remote := field(t, deps, "wire-format", zon.Object)
	if field(t, remote, "url", zon.String).Text != "https://example.org/codec/archive/v0.0.0.tar.gz" ||
		field(t, remote, "hash", zon.String).Text != "codec-0.0.0-f1TsMLQ9AADsNCjypLj2ndLsvcSlAdPsdaosll7LmJoD" ||
		!field(t, remote, "lazy", zon.Boolean).Bool {
		t.Fatal("unexpected remote dependency")
	}

	local := field(t, deps, "assets", zon.Object)
	assets := readManifest(t, filepath.Join(root, field(t, local, "path", zon.String).Text))
	if field(t, assets, "name", zon.Enum).Text != "assets" {
		t.Fatal("wrong local package")
	}
	if _, ok := assets.Lookup("dependencies"); ok {
		t.Fatal("expected optional dependencies to be absent")
	}

	checkout := readManifest(t, filepath.Join(base, "codec"))
	field(t, checkout, "dependencies", zon.Empty)
	name := field(t, checkout, "name", zon.Enum)
	fingerprint := field(t, checkout, "fingerprint", zon.Integer)
	type identity struct{ name, fingerprint string }
	overrides := map[identity]string{{"codec", "f81ad12930ec547f"}: "overrides/codec fork"}
	fork, ok := overrides[identity{name.Text, fingerprint.Int.Text(16)}]
	if !ok {
		t.Fatal("unresolved checkout", name.Text, fingerprint.Int)
	}
	args := []string{"zig", "build", "--fork=" + fork, "--system", "system packages"}
	if !reflect.DeepEqual(args, []string{"zig", "build", "--fork=overrides/codec fork", "--system", "system packages"}) {
		t.Fatal(args)
	}
}

func TestRichManifest(t *testing.T) {
	m := readManifest(t, filepath.Join("../testdata", "valid", "manifests", "workbench"))
	if field(t, m, "name", zon.Enum).Text != "workbench" ||
		field(t, m, "version", zon.String).Text != "2.0.0-dev" ||
		field(t, m, "minimum_zig_version", zon.String).Text != "0.17.1" ||
		field(t, m, "fingerprint", zon.Integer).Int.Text(16) != "3b91c4e2a7085f12" {
		t.Fatal("unexpected workbench metadata")
	}
	paths := field(t, m, "paths", zon.Array).Elements
	if len(paths) != 1 || paths[0].Kind != zon.String || paths[0].Text != "" {
		t.Fatalf("unexpected paths: %+v", paths)
	}

	deps := field(t, m, "dependencies", zon.Object)
	if len(deps.Fields) != 11 {
		t.Fatalf("got %d dependencies, want 11", len(deps.Fields))
	}
	eagerLocal := field(t, deps, "core_bridge", zon.Object)
	if field(t, eagerLocal, "path", zon.String).Text != "./pkg/core-bridge" {
		t.Fatal("unexpected core_bridge path")
	}
	if _, ok := eagerLocal.Lookup("lazy"); ok {
		t.Fatal("expected core_bridge to omit lazy")
	}
	lazyLocal := field(t, deps, "fits_reader", zon.Object)
	if field(t, lazyLocal, "path", zon.String).Text != "./pkg/fits-reader" || !field(t, lazyLocal, "lazy", zon.Boolean).Bool {
		t.Fatal("unexpected fits_reader dependency")
	}
	quotedDep := field(t, deps, "spectral-data", zon.Object)
	if !strings.HasSuffix(field(t, quotedDep, "url", zon.String).Text, ".tgz") {
		t.Fatal("unexpected spectral-data url")
	}
	assetDep := field(t, deps, "star_catalog", zon.Object)
	if !strings.HasPrefix(field(t, assetDep, "hash", zon.String).Text, "N-V-") {
		t.Fatal("unexpected star_catalog hash")
	}

	thirdParty := field(t, m, "third_party", zon.Array).Elements
	if len(thirdParty) != 3 {
		t.Fatalf("got %d third_party entries, want 3", len(thirdParty))
	}
	if field(t, thirdParty[1], "name", zon.String).Text != "spectral-data" ||
		field(t, thirdParty[1], "license", zon.String).Text != "MIT AND CC-BY-4.0" {
		t.Fatalf("unexpected third_party[1]: %+v", thirdParty[1])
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
