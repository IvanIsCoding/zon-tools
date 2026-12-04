package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/IvanIsCoding/zon-tools/internal/testcorpus"
	zon "github.com/IvanIsCoding/zon-tools/zonlib"
	"github.com/IvanIsCoding/zon-tools/zonlib/astjson"
	"github.com/IvanIsCoding/zon-tools/zonlib/edit"
	"github.com/itchyny/gojq"
)

func invoke(args []string, src string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	code := run(args, strings.NewReader(src), &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestIdentity(t *testing.T) {
	testcorpus.Run(t, "../../testdata", func(t *testing.T, src []byte, valid bool) {
		v, err := zon.Parse(src)
		if !valid {
			code, out, _ := invoke([]string{"."}, string(src))
			if code == 0 || out != "" {
				t.Fatalf("invalid input: %d %q", code, out)
			}
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		b, err := astjson.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			args []string
			want string
		}{
			{[]string{".", "-"}, zon.Format(v) + "\n"},
			{[]string{"--json", "."}, string(b) + "\n"},
		} {
			code, out, diag := invoke(tc.args, string(src))
			if code != 0 || out != tc.want {
				t.Fatalf("%v: got %d %q %s, want %q", tc.args, code, out, diag, tc.want)
			}
		}
	})
}

func TestManifest(t *testing.T) {
	const file = "../../testdata/valid/manifests/toolbox/build.zig.zon"
	for _, tc := range []struct{ filter, want string }{
		{`.dependencies["wire-format"].url`, `"https://example.org/codec/archive/v0.0.0.tar.gz"` + "\n"},
		{`.dependencies."wire-format".lazy`, "true\n"},
		{`.dependencies[] | .lazy`, "true\nnull\n"},
		{`.dependencies["wire-format"].hash[-44:] | base64decode | .[:4] | hex`, "\"7f54ec30\"\n"},
		{`.dependencies["wire-format"].hash | split("-")[0]`, "\"codec\"\n"},
		{".paths[0]", "\"build.zig\"\n"},
	} {
		code, out, err := invoke([]string{tc.filter, file}, "")
		if code != 0 || out != tc.want {
			t.Errorf("%s: %d %q %s", tc.filter, code, out, err)
		}
	}
}

func TestSelections(t *testing.T) {
	const values = `.{ .@"\xff" = .blue, .count = 900719925474099312345, .hex = -0x1.fp-3, .raw = "\xff" }`
	for _, tc := range []struct {
		src, filter, want string
		json              bool
	}{
		{`"/wA="`, "base64decode", `{"kind":"string","value":{"base64":"/wA="}}` + "\n", true},
		{`.{ "/wA=", "_wA", "+w", "-w==", "" }`, ".[] | base64decode | hex", "\"ff00\"\n\"ff00\"\n\"fb\"\n\"fb\"\n\"\"\n", false},
		{`"é"`, "hex", "\"c3a9\"\n", false},
		{`.{ .{ .x = null }, .{ .x = false }, .{ .y = true }, null }`, `.[] | has("x")`, "true\ntrue\nfalse\nfalse\n", false},
		{`.{ .{ .x = null }, .{ .y = 1 } }`, `.[] | select(has("x")) | .x`, "null\n", false},
		{`.{ .key = "\xff", .@"\xff" = null }`, "has(.key)", "true\n", false},
		{`.{ 0, 2, -1, 900719925474099312345 }`, "has(.[])", "true\ntrue\nfalse\nfalse\n", false},
		{`.{ 1 }`, "has(.5)", "true\n", false},
		{`.{ false, null, 0, "", .blue, .{} }`, ".[] | select(.)", "0\n\"\"\n.blue\n.{}\n", false},
		{`.{ .flags = .{ false, true, true }, .x = 2 }`, "select(.flags[]) | .x", "2\n2\n", false},
		{`.{ .flags = .{} }`, "select(.flags[])", "", false},
		{`.{ .{ .name = .debug }, .{ .name = .release } }`, `.[] | select(.name == "debug") | .name`, ".debug\n", false},
		{`.{ 900719925474099312345, 900719925474099312346 }`, ".[] | select(. > 900719925474099312345)", "900719925474099312346\n", false},
		{values, `[.count, .raw, .["missing"]]`, ".{ 900719925474099312345, \"\\xff\", null }\n", false},
		{`.{ .blue, 0, "", .{}, false, null }`, ".[] | not", "false\nfalse\nfalse\nfalse\ntrue\ntrue\n", false},
		{`"abcde"`, ".[1:4]", "\"bcd\"\n", false},
		{`"abcde"`, ".[-3:-1]", "\"cd\"\n", false},
		{`"abcde"`, ".[9:1]", "\"\"\n", false},
		{`"abcde"`, ".[-999999999999999999999:999999999999999999999]", "\"abcde\"\n", false},
		{`"é"`, ".[:1] | hex", "\"c3\"\n", false},
		{`"a::b::"`, `split("::")[]`, "\"a\"\n\"b\"\n\"\"\n", false},
		{`""`, `split("-")[]`, "", false},
		{`"A\xff"`, `split("")[] | hex`, "\"41\"\n\"ff\"\n", false},
		{`"123456789"`, "crc32", "3421780262\n", false},
		{`""`, "crc32", "0\n", false},
		{`"\xff"`, "crc32", "4278190080\n", false},
		{`"\x01\x02\x03\xff"`, "u32le", "4278387201\n", false},
		{"1", "shl(63) | shr(63)", "1\n", false},
		{"18446744073709551615", "shl(1), shr(63), shl(64), shr(64)", "18446744073709551614\n1\n0\n0\n", false},
		{"null", "bit_or(9223372036854775808; 1)", "9223372036854775809\n", false},
		{values, ".[]", `{"kind":"enum","value":"blue"}
{"kind":"integer","value":"900719925474099312345"}
{"kind":"float","value":"-0x1.fp-3"}
{"kind":"string","value":{"base64":"/w=="}}
`, true},
		{values, ".[]", ".blue\n900719925474099312345\n-0x1.fp-3\n\"\\xff\"\n", false},
		{`.{ .@"a.b" = 7 }`, `.["a\u002eb"]`, "7\n", false},
		{`.{ .kind = "x", .value = 5 }`, ".kind", `"x"` + "\n", false},
		{`.{ .{1,2}, .{3,4} }`, ".[][]", "1\n2\n3\n4\n", false},
		{`.{ .{ .x = 1 }, false, .{ .y = 2 }, null, .{ .x = 3 } }`, ".[] | .x?", "1\nnull\nnull\n3\n", false},
		{`.{ .{ .@"a-b" = 1 }, 2 }`, `.[] | .["a-b"]?`, "1\n", false},
		{`.{ .{1,2}, true, .{3} }`, ".[] | .[1]?", "2\nnull\n", false},
		{`.{ .{1}, true, null, .{2} }`, "[.[][]?]", ".{ 1, 2 }\n", false},
		{`.{ .a = 1 }`, ".a.b?", "", false},
		{".{}", ".[]", "", false},
		{".{}", ".x[0].y", "null\n", false},
		{".{}", ".[0]", "null\n", false},
		{"null", ".x", "null\n", false},
		{".{1}", ".[18446744073709551617]", "null\n", false},
	} {
		args := []string{tc.filter}
		if tc.json {
			args = append([]string{"--json"}, args...)
		}
		code, out, diag := invoke(args, tc.src)
		if code != 0 || out != tc.want {
			t.Errorf("%s on %s: %d %q %s, want %q", tc.filter, tc.src, code, out, diag, tc.want)
		}
	}
}

// These filters produce only numbers and booleans, so their text output can be
// compared directly across JSON and ZON.
func TestStreamOperatorsAgainstGojq(t *testing.T) {
	input := map[string]any{"a": []any{0, false, nil}, "b": []any{true, false}, "none": []any{}}
	const src = `.{ .a = .{ 0, false, null }, .b = .{ true, false }, .none = .{} }`
	for _, filter := range []string{
		".a[], .b[], .a[] | not", ".a[] | (., .) | not",
		".a[] and .b[]", ".a[] or .b[]", ".none[] and .bad[]",
		".a[] and .none[]", ".a[] or .none[]", "false and .bad[]", "true or .bad[]",
		"true or false and false", "((true or false) and false)",
		"(.a, .b)[0]", "(1, .bad[], 2)?", "(1, 2 | .bad)?",
		"select(has(\"a\") and (.missing | not)) | .a[0]",
	} {
		t.Run(filter, func(t *testing.T) {
			q, err := gojq.Parse(filter)
			if err != nil {
				t.Fatal(err)
			}
			var want strings.Builder
			results := q.Run(input)
			for v, ok := results.Next(); ok; v, ok = results.Next() {
				if err, ok := v.(error); ok {
					t.Fatal(err)
				}
				fmt.Fprintln(&want, v)
			}
			code, out, diag := invoke([]string{filter}, src)
			if code != 0 || out != want.String() || diag != "" {
				t.Fatalf("got %d %q %s, want %q", code, out, diag, want.String())
			}
		})
	}
}

func TestUnsupportedFilters(t *testing.T) {
	for _, filter := range []string{
		"..", ".x = 1", ".x += 1", "map(.)", ".x | length", "false and length", "true or (1 + 2)", "not(.)",
		".x[.y]", ".x[.start:]", " .[-1]", ".[1.5]", ".x[0?]", `.["x\(.)"]`, `."x\(.)"`,
		"def x: .; .", "include \"x\"; .", "import \"x\" as m; .", ". as $x | .",
		".[] | .[def x: 1; 0]",
	} {
		code, out, err := invoke([]string{filter}, ".{}")
		if code != 2 || out != "" || !strings.Contains(err, "unsupported filter") {
			t.Errorf("%q: %d %q %s", filter, code, out, err)
		}
	}
}

func TestErrors(t *testing.T) {
	for _, tc := range []struct {
		filter, src, diagnostic string
		code                    int
	}{
		{".[] | base64decode", `.{ "T0s=", "a===" }`, "base64decode", 1},
		{"base64decode", "42", "base64decode requires a string", 1},
		{"hex", ".blue", "hex requires a string", 1},
		{".a.b?", "1", `field "a" from integer`, 1},
		{".a? | .b", ".{ .a = 1 }", `field "b" from integer`, 1},
		{".a | .?", "1", `field "a" from integer`, 1},
		{"true and .bad[]", "null", "iterate over null", 1},
		{"false or .bad[]", "null", "iterate over null", 1},
		{"1, .bad[]", "null", "iterate over null", 1},
		{`split("-")`, "42", "split requires a string", 1},
		{"split(1)", `"abc"`, "literal string separator", 2},
		{".[:1]", ".blue", "cannot slice", 1},
		{"crc32", "42", "requires a string", 1},
		{"u32le", "42", "requires a four-byte string", 1},
		{"u32le", `"abc"`, "four bytes", 1},
		{"u32le", `"abcde"`, "four bytes", 1},
		{"shl(-1)", "1", "shl", 1},
		{"shr(1)", "18446744073709551616", "shr", 1},
		{"bit_or(1; true)", "null", "integer", 1},
		{"shl", "1", "requires one shift count", 2},
		{"bit_or(1)", "1", "requires two arguments", 2},
		{"has", "null", "one argument", 2},
		{"select(.x;.y)", "null", "one argument", 2},
		{`has("x")`, ".{1}", "has", 1},
		{"has(0)", ".{ .x = 1 }", "has", 1},
		{"select(.x)", "42", "cannot read field", 1},
		{".[", "null", "invalid filter syntax", 2},
		{".x", "1", `field "x" from integer`, 1},
		{".[0]", ".blue", "index 0 from enum", 1},
		{".[]", "null", "iterate over null", 1},
		{".[] | .x", ".{ .{ .x = 1 }, true }", `field "x" from bool`, 1},
	} {
		code, out, err := invoke([]string{tc.filter}, tc.src)
		if code != tc.code || out != "" || !strings.Contains(err, tc.diagnostic) {
			t.Errorf("%q: %d %q %s", tc.filter, code, out, err)
		}
	}
}

func TestRawOutput(t *testing.T) {
	const src = `.{ .items = .{ "say \"hi\"\\path\nnext\t\xff\x00", "", .blue, 42, .{ "nested" } } }`
	for _, flag := range []string{"-r", "--raw-output"} {
		code, out, diag := invoke([]string{flag, ".items[]"}, src)
		want := "say \"hi\"\\path\nnext\t\xff\x00\n\n.blue\n42\n.{ \"nested\" }\n"
		if code != 0 || out != want {
			t.Errorf("%s: got %d %q %s, want %q", flag, code, out, diag, want)
		}
	}
	code, out, diag := invoke([]string{"--json", "-r", "."}, src)
	if code != 2 || out != "" || !strings.Contains(diag, "--raw-output") {
		t.Errorf("conflicting modes: got %d %q %s", code, out, diag)
	}
}

func TestCLI(t *testing.T) {
	for _, tc := range []struct {
		name     string
		args     []string
		wantCode int
	}{
		{"help", []string{"-h"}, 0},
		{"unknown flag", []string{"-unknown"}, 2},
		{"missing filter", nil, 2},
		{"extra args", []string{".", "a", "b"}, 2},
		{"missing file", []string{".", "absent.zon"}, 1},
		{"unknown format", []string{"--format=yaml", "."}, 2},
		{"format conflicts with json", []string{"--format=plain", "--json", "."}, 2},
		{"format conflicts with raw", []string{"--format=plain", "-r", "."}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, out, diag := invoke(tc.args, "")
			if code != tc.wantCode || out != "" || diag == "" {
				t.Fatalf("code=%d (want %d) out=%q diag=%q", code, tc.wantCode, out, diag)
			}
		})
	}
}

func TestFormatsAndKeys(t *testing.T) {
	const file = "../../testdata/valid/manifests/toolbox/build.zig.zon"
	for _, tc := range []struct {
		name string
		args []string
		src  string
		want string
	}{
		{"plain enum", []string{"--format=plain", ".name", file}, "", "toolbox\n"},
		{"plain quoted enum", []string{"--format=plain", "."}, `.@"wire-format"`, "wire-format\n"},
		{"plain string and scalar", []string{"--format=plain", ".[]"}, `.{ "1.2.0", .toolbox, 42 }`, "1.2.0\ntoolbox\n42\n"},
		{"format zon explicit", []string{"--format=zon", ".name", file}, "", ".toolbox\n"},
		{"format json explicit", []string{"--format=json", ".name", file}, "", `{"kind":"enum","value":"toolbox"}` + "\n"},
		{"format raw explicit", []string{"--format=raw", ".version", file}, "", "1.2.0\n"},
		{"keys_unsorted", []string{"-r", ".dependencies | keys_unsorted[]", file}, "", "wire-format\nassets\n"},
		{"keys sorted", []string{"-r", ".dependencies | keys[]", file}, "", "assets\nwire-format\n"},
		{"to_entries key", []string{"-r", ".dependencies | to_entries[] | .key", file}, "", "wire-format\nassets\n"},
		{"to_entries value url", []string{"-r", ".dependencies | to_entries[] | .value.url", file}, "", "https://example.org/codec/archive/v0.0.0.tar.gz\nnull\n"},
		{"collect array", []string{"[.dependencies[] | .url]", file}, "", ".{ \"https://example.org/codec/archive/v0.0.0.tar.gz\", null }\n"},
		{"collect empty", []string{"[.[]]"}, ".{}", ".{}\n"},
		{"object reshape", []string{"{ name, version }", file}, "", ".{\n    .name = .toolbox,\n    .version = \"1.2.0\",\n}\n"},
		{"object dep urls", []string{"[.dependencies | to_entries[] | { dep: .key, url: .value.url }]", file}, "", ".{ .{\n    .dep = \"wire-format\",\n    .url = \"https://example.org/codec/archive/v0.0.0.tar.gz\",\n}, .{\n    .dep = \"assets\",\n    .url = null,\n} }\n"},
		{"ident keys", []string{"--format=ident", ".dependencies | keys_unsorted[]", file}, "", "@\"wire-format\"\nassets\n"},
		{"ident keyword enum", []string{"--format=ident", "."}, `.@"if"`, "@\"if\"\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, out, diag := invoke(tc.args, tc.src)
			if code != 0 || out != tc.want {
				t.Fatalf("got code=%d out=%q diag=%q, want %q", code, out, diag, tc.want)
			}
		})
	}

	for _, tc := range []struct {
		name, src string
	}{
		{"ident scalar", "42"},
		{"ident empty string", `""`},
		{"ident nul string", `"\x00"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, out, diag := invoke([]string{"--format=ident", "."}, tc.src)
			if code != 1 || out != "" || !strings.Contains(diag, "ZON identifier") {
				t.Fatalf("got code=%d out=%q diag=%q", code, out, diag)
			}
		})
	}
}

func TestZonqIdentDrivesZonEdit(t *testing.T) {
	src, err := os.ReadFile("../../testdata/valid/manifests/toolbox/build.zig.zon")
	if err != nil {
		t.Fatal(err)
	}
	code, out, diag := invoke([]string{"--format=ident", ".dependencies | keys_unsorted[]"}, string(src))
	if code != 0 {
		t.Fatalf("zonq failed: %d %s", code, diag)
	}
	edited := src
	for _, dep := range strings.Fields(out) {
		edited, err = edit.Apply(edited, []string{"set", ".dependencies." + dep + ".lazy", "true"})
		if err != nil {
			t.Fatalf("edit %s: %v", dep, err)
		}
	}
	code, lazyOut, diag := invoke([]string{".dependencies[] | .lazy"}, string(edited))
	if code != 0 || lazyOut != "true\ntrue\n" {
		t.Fatalf("after edit: code=%d out=%q diag=%q", code, lazyOut, diag)
	}
}

func TestExitStatus(t *testing.T) {
	for _, tc := range []struct {
		args      []string
		src, want string
		code      int
	}{
		{[]string{"-e", ".[]"}, ".{false, true}", "false\ntrue\n", 0},
		{[]string{"--exit-status", ".[]"}, ".{true, false}", "true\nfalse\n", 1},
		{[]string{"-e", ".[]"}, ".{true, null}", "true\nnull\n", 1},
		{[]string{"-e", "-r", "."}, `"false"`, "false\n", 0},
		{[]string{"-e", "-r", "."}, `""`, "\n", 0},
		{[]string{"-e", "."}, "0", "0\n", 0},
		{[]string{"-e", "."}, ".{}", ".{}\n", 0},
		{[]string{"-e", ".[]"}, ".{}", "", 4},
		{[]string{"-e", "--json", "."}, "false", `{"kind":"bool","value":false}` + "\n", 1},
		{[]string{"-e", ".["}, "null", "", 2},
		{[]string{"-e", "."}, "{", "", 5},
		{[]string{"-e", ".x"}, "42", "", 5},
		{[]string{"-e", "--format=ident", ".[]"}, `.{ "ok", false }`, "", 5},
	} {
		code, out, diag := invoke(tc.args, tc.src)
		wantDiagnostic := tc.code == 2 || tc.code == 5
		if code != tc.code || out != tc.want || (diag != "") != wantDiagnostic {
			t.Errorf("%v on %q: got %d, stdout %q, stderr %q", tc.args, tc.src, code, out, diag)
		}
	}
}

func TestExitStatusWriteFailure(t *testing.T) {
	var stderr bytes.Buffer
	closed, writer := io.Pipe()
	closed.Close()
	defer writer.Close()
	if code := run([]string{"-e", "."}, strings.NewReader("false"), writer, &stderr); code != 5 || stderr.Len() == 0 {
		t.Fatalf("got %d, stderr %q", code, stderr.String())
	}
}

func TestNullOutput(t *testing.T) {
	for _, tc := range []struct {
		args         []string
		src, want    string
		status       int
		wantNulError bool
	}{
		{[]string{"-0", "-r", ".[]"}, `.{ "a\nb", "", "\xff" }`, "a\nb\x00\x00\xff\x00", 0, false},
		{[]string{"--null-output", "--format=plain", "."}, ".blue", "blue\x00", 0, false},
		{[]string{"-0", "--format=ident", "."}, `"wire-format"`, "@\"wire-format\"\x00", 0, false},
		{[]string{"-0", "."}, `"\x00"`, `"\x00"` + "\x00", 0, false},
		{[]string{"--json", "-0", "."}, `"\x00"`, `{"kind":"string","value":"\u0000"}` + "\x00", 0, false},
		{[]string{"-0", "-e", "-r", "."}, `""`, "\x00", 0, false},
		{[]string{"-0", ".[]"}, ".{}", "", 0, false},
		{[]string{"-0", "-e", ".[]"}, ".{}", "", 4, false},
		{[]string{"-0", "-e", "."}, "false", "false\x00", 1, false},
		{[]string{"-0", "-e", "."}, "null", "null\x00", 1, false},
		{[]string{"-0", "-r", ".[]"}, `.{ "ok", "a\x00b" }`, "", 1, true},
		{[]string{"-0", "-r", "."}, `"\x00a"`, "", 1, true},
		{[]string{"-0", "-e", "--format=plain", ".[]"}, `.{ "ok", "a\x00b" }`, "", 5, true},
		{[]string{"-r", "."}, `"a\x00b"`, "a\x00b\n", 0, false},
	} {
		code, out, diag := invoke(tc.args, tc.src)
		if code != tc.status || out != tc.want || (diag != "") != tc.wantNulError || tc.wantNulError && !strings.Contains(diag, "NUL byte") {
			t.Errorf("%v on %q: got %d, stdout %q, stderr %q", tc.args, tc.src, code, out, diag)
		}
	}
	if code, out, diag := invoke(nil, ""); code != 2 || out != "" || diag == "" {
		t.Fatalf("0 args: got code=%d out=%q diag=%q, want usage exit 2", code, out, diag)
	}
}
