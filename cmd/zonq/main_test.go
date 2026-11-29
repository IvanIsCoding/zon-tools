package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/IvanIsCoding/zon-tools/internal/testcorpus"
	zon "github.com/IvanIsCoding/zon-tools/zonlib"
	"github.com/IvanIsCoding/zon-tools/zonlib/astjson"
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
		{values, ".[]", `{"kind":"enum","value":"blue"}
{"kind":"integer","value":"900719925474099312345"}
{"kind":"float","value":"-0x1.fp-3"}
{"kind":"string","value":{"base64":"/w=="}}
`, true},
		{values, ".[]", ".blue\n900719925474099312345\n-0x1.fp-3\n\"\\xff\"\n", false},
		{`.{ .@"a.b" = 7 }`, `.["a\u002eb"]`, "7\n", false},
		{`.{ .kind = "x", .value = 5 }`, ".kind", `"x"` + "\n", false},
		{`.{ .{1,2}, .{3,4} }`, ".[][]", "1\n2\n3\n4\n", false},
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

func TestUnsupportedFilters(t *testing.T) {
	for _, filter := range []string{
		"..", ".x?", ".x = 1", ".x += 1", "map(.)", ".x | length", ".x,.y",
		".x[.y]", ".x[1:]", " .[-1]", ".[1.5]", ".x[0?]", `.["x\(.)"]`, `."x\(.)"`,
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
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, out, diag := invoke(tc.args, "")
			if code != tc.wantCode || out != "" || diag == "" {
				t.Fatalf("code=%d (want %d) out=%q diag=%q", code, tc.wantCode, out, diag)
			}
		})
	}
}
