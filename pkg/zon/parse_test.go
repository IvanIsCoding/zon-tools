package zon_test

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/IvanIsCoding/go-zon/internal/testcorpus"
	"github.com/IvanIsCoding/go-zon/pkg/zon"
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
	src := "\ufeff.{ // values\r\n null, false, true, .blue, .{}, 0b11, - 0o7, 0xFF_FF, 1e+23, -0.0, 0x1.fp-3, nan, inf, - // comment\n inf, 'λ', \"\\x00\\xff\",\n\\\\first\r\n \\\\second\n,}"
	values := parse(t, src).Elements
	want := []zon.Kind{zon.Null, zon.Boolean, zon.Boolean, zon.Enum, zon.Empty, zon.Integer, zon.Integer, zon.Integer, zon.Float, zon.Float, zon.Float, zon.Float, zon.Float, zon.Float, zon.Character, zon.String, zon.String}
	if len(values) != len(want) {
		t.Fatalf("%d values", len(values))
	}
	for i, v := range values {
		if v.Kind != want[i] {
			t.Errorf("%d: kind %s", i, v.Kind)
		}
	}
	if values[1].Bool || !values[2].Bool || values[3].Text != "blue" || values[5].Int.Int64() != 3 || values[6].Int.Int64() != -7 || values[7].Int.Int64() != 65535 || values[9].Text != "-0.0" || values[14].Char != 'λ' || values[15].Text != "\x00\xff" || values[16].Text != "first\nsecond" {
		t.Fatal(values)
	}
}

func TestErrors(t *testing.T) {
	for _, src := range []string{"", "1 2", "01", "0x_1", "-0xinf", "//\t1", "9e+", "1__0", "-0", "-nan", "'ab'", `"\q"`, `"\u{d800}"`, "foo()", "(true)", ".if", ` .@"" `, `.@"\x00"`, ".{.a=1,2}", ".{1,,}", ".{.a=1", string([]byte{255}), strings.Repeat(".{", 1200) + "0" + strings.Repeat("}", 1200)} {
		var e *zon.ParseError
		if _, err := zon.Parse([]byte(src)); !errors.As(err, &e) {
			t.Errorf("wanted parse error for %.40q, got %v", src, err)
		}
	}
	const dup = ".{.a=\"λ\",\n .@\"\\x61\"=2}"
	var e *zon.ParseError
	_, err := zon.Parse([]byte(dup))
	if !errors.As(err, &e) || e.Offset != strings.Index(dup, "@") || e.Line != 2 || e.Column != 3 {
		t.Fatal(err)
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
	base := filepath.Join("../../testdata", "valid", "manifests")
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

func FuzzParse(f *testing.F) {
	for _, s := range []string{"", ".{.foo=.{1,2}}", `"\xFF"`, "λ"} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, src []byte) {
		v, err := zon.Parse(src)
		if err == nil && (v.Span.Start < 0 || v.Span.End > len(src) || v.Span.End <= v.Span.Start) {
			t.Fatal(v.Span)
		}
	})
}

func TestConformanceCorpus(t *testing.T) {
	testcorpus.Run(t, "../../testdata", func(t *testing.T, src []byte, valid bool) {
		_, err := zon.Parse(src)
		if (err == nil) != valid {
			t.Fatalf("want valid=%t, parse error=%v", valid, err)
		}
	})
}
