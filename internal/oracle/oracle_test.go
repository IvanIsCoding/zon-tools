// Package oracle tests the public Go parser against Zig compiled to Wasm.
package oracle_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/IvanIsCoding/zon-tools/internal/testcorpus"
	zon "github.com/IvanIsCoding/zon-tools/zonlib"
	"github.com/IvanIsCoding/zon-tools/zonlib/edit"
	"github.com/google/go-cmp/cmp"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
)

type event struct{ Kind, Data string }

func requireZigVersion(t *testing.T) {
	t.Helper()
	version, err := exec.Command("zig", "version").Output()
	if err != nil {
		t.Fatalf("zig version: %v", err)
	}
	if strings.TrimSpace(string(version)) != "0.17.1" {
		t.Fatalf("oracle requires Zig 0.17.1, found %s", version)
	}
}

func buildGuest(t *testing.T, source, target string, options ...string) []byte {
	t.Helper()
	requireZigVersion(t)
	path := filepath.Join(t.TempDir(), "oracle.wasm")
	args := []string{"build-exe", source, "-target", target, "-O", "ReleaseSafe", "-femit-bin=" + path}
	cmd := exec.Command("zig", append(args, options...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build Wasm guest: %v\n%s", err, out)
	}
	wasm, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return wasm
}

// runWASIGuest runs a Zig stdout oracle inside wazero. Fixtures are embedded
// by Zig at compile time, so the guest needs no host filesystem access.
func runWASIGuest(t *testing.T, source string) []byte {
	t.Helper()
	wasm := buildGuest(t, source, "wasm32-wasi")
	ctx := context.Background()
	rt := wazero.NewRuntime(ctx)
	defer rt.Close(ctx)
	if _, err := wasi_snapshot_preview1.Instantiate(ctx, rt); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	config := wazero.NewModuleConfig().WithStdout(&stdout).WithStderr(&stderr)
	if _, err := rt.InstantiateWithConfig(ctx, wasm, config); err != nil {
		t.Fatalf("run %s in wazero: %v\n%s", source, err, stderr.Bytes())
	}
	return stdout.Bytes()
}

type zigOracle struct {
	rt     wazero.Runtime
	mod    wazero.CompiledModule
	events *[]event
}

func newZigOracle(t *testing.T) *zigOracle {
	t.Helper()
	ctx := context.Background()
	rt := wazero.NewRuntime(ctx)
	t.Cleanup(func() { _ = rt.Close(ctx) })
	var events []event
	record := func(_ context.Context, m api.Module, kp, kl, dp, dl uint32) {
		kind, ok := m.Memory().Read(kp, kl)
		if !ok {
			panic("invalid guest event kind range")
		}
		// A zero-length Zig slice may have an undefined pointer.
		var data []byte
		if dl != 0 {
			data, ok = m.Memory().Read(dp, dl)
			if !ok {
				panic("invalid guest event payload range")
			}
		}
		events = append(events, event{string(kind), string(data)})
	}
	_, err := rt.NewHostModuleBuilder("host").NewFunctionBuilder().WithFunc(record).Export("event").Instantiate(ctx)
	if err != nil {
		t.Fatal(err)
	}
	mod, err := rt.CompileModule(ctx, buildGuest(t, "guest/oracle.zig", "wasm32-freestanding", "-fno-entry", "-rdynamic"))
	if err != nil {
		t.Fatal(err)
	}
	return &zigOracle{rt: rt, mod: mod, events: &events}
}

func (o *zigOracle) inspect(t *testing.T, src []byte) (uint64, []event) {
	t.Helper()
	ctx := context.Background()
	*o.events = nil
	m, err := o.rt.InstantiateModule(ctx, o.mod, wazero.NewModuleConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close(ctx)
	size := uint64(len(src))
	ptr, err := m.ExportedFunction("input").Call(ctx, size)
	if err != nil {
		t.Fatal(err)
	}
	if !m.Memory().Write(uint32(ptr[0]), src) {
		t.Fatal("invalid guest input range")
	}
	result, err := m.ExportedFunction("inspect").Call(ctx, ptr[0], size)
	if err != nil {
		t.Fatalf("Zig guest trapped: %v", err)
	}
	return result[0], slices.Clone(*o.events)
}

func TestZigOracle(t *testing.T) {
	oracle := newZigOracle(t)
	testcorpus.Run(t, "../../testdata", func(t *testing.T, src []byte, valid bool) {
		status, zigEvents := oracle.inspect(t, src)
		value, err := zon.Parse(src)
		if status > 1 || (status == 1) != valid || (err == nil) != valid {
			t.Fatalf("want valid=%t, Zig status=%d, Go error=%v", valid, status, err)
		}
		if valid {
			var goEvents []event
			visit(t, value, &goEvents)
			if diff := cmp.Diff(zigEvents, goEvents); diff != "" {
				t.Fatalf("decoded values (-Zig +Go):\n%s", diff)
			}
		}
	})
}

// TestZigEditOracle verifies that zonlib/edit outputs on real manifests and
// tricky comment/formatting cases are accepted by Zig 0.17.1 and decode to the
// exact same values as Go.
func TestZigEditOracle(t *testing.T) {
	oracle := newZigOracle(t)

	readFile := func(rel string) []byte {
		t.Helper()
		b, err := os.ReadFile(filepath.Join("../../testdata", rel))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}

	cases := []struct {
		name string
		src  []byte
		args []string
	}{
		{
			name: "toolbox bump version, dep url/hash, paths",
			src:  readFile("valid/manifests/toolbox/build.zig.zon"),
			args: []string{
				"set", ".version", `"1.3.0"`,
				"--then", "set", `.dependencies.@"wire-format".url`, `"https://example.org/codec/v1.tar.gz"`,
				"--then", "set", `.dependencies.@"wire-format".hash`, `"codec-1.0.0-new"`,
				"--then", "remove", `.dependencies.@"wire-format".lazy`,
				"--then", "add", ".paths", `"docs"`,
				"--then", "remove", ".paths", `"LICENSE"`,
			},
		},
		{
			name: "workbench replace local dep with remote and add new dep",
			src:  readFile("valid/manifests/workbench/build.zig.zon"),
			args: []string{
				"remove", ".dependencies.core_bridge.path",
				"--then", "set", ".dependencies.core_bridge.url", `"https://example.org/core.tar.gz"`,
				"--then", "set", ".dependencies.core_bridge.hash", `"core-0.1.0-abc"`,
				"--then", "set", ".dependencies.zlog", `.{ .url = "https://example.org/zlog.tar.gz", .lazy = true }`,
				"--then", "remove", `.dependencies.@"spectral-data"`,
			},
		},
		{
			name: "codec populate empty dependencies and edit enum/hex",
			src:  readFile("valid/manifests/codec/build.zig.zon"),
			args: []string{
				"set", ".dependencies.util", `.{ .path = "../util" }`,
				"--then", "set", ".name", ".codec_v2",
				"--then", "set", ".fingerprint", "0x1234abcd",
			},
		},
		{
			name: "drain array to empty and repopulate",
			src:  []byte(".{ .xs = .{ 1, 2, 1 } }\n"),
			args: []string{
				"remove", ".xs", "1",
				"--then", "remove", ".xs", "2",
				"--then", "add", ".xs", "99",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			edited, err := edit.Apply(tc.src, tc.args)
			if err != nil {
				t.Fatalf("edit.Apply: %v", err)
			}
			status, zigEvents := oracle.inspect(t, edited)
			if status != 1 {
				t.Fatalf("Zig rejected edited document (status=%d):\n%s", status, edited)
			}
			value, err := zon.Parse(edited)
			if err != nil {
				t.Fatalf("zon.Parse edited document: %v\n%s", err, edited)
			}
			var goEvents []event
			visit(t, value, &goEvents)
			if diff := cmp.Diff(zigEvents, goEvents); diff != "" {
				t.Fatalf("edited document mismatch (-Zig +Go):\n%s\ndocument:\n%s", diff, edited)
			}
		})
	}
}

func visit(t *testing.T, v zon.Value, out *[]event) {
	t.Helper()
	e := event{Kind: string(v.Kind)}
	switch v.Kind {
	case zon.Integer:
		e.Data = v.Int.String()
	case zon.Character:
		e.Data = strconv.Itoa(int(v.Char))
	case zon.Boolean:
		e.Data = strconv.FormatBool(v.Bool)
	case zon.Enum, zon.String:
		e.Data = v.Text
	case zon.Float:
		e.Data = parseZonFloatBits(t, v.Text)
	}
	*out = append(*out, e)
	for _, item := range v.Elements {
		visit(t, item, out)
	}
	for _, f := range v.Fields {
		*out = append(*out, event{"field", f.Name})
		visit(t, f.Value, out)
	}
	if v.Kind == zon.Array || v.Kind == zon.Object {
		*out = append(*out, event{"end", ""})
	}
}

// TestZigImportOracle validates all valid fixtures using Zig's language-level
// `@import("*.zon")` rather than `std.zig.Zoir`, comparing Zig's JSON output
// side-by-side against Go's parsed values.
func TestZigImportOracle(t *testing.T) {
	workDir := t.TempDir()
	guestSrc, err := os.ReadFile("guest/import_oracle.zig")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "import_oracle.zig"), guestSrc, 0600); err != nil {
		t.Fatal(err)
	}

	validRoot := filepath.Join("../../testdata", "valid")
	var fixtures []string
	var body strings.Builder
	body.WriteString("const std = @import(\"std\");\n")
	body.WriteString("pub fn run(jw: *std.json.Stringify, comptime emit: anytype) !void {\n")

	err = fs.WalkDir(os.DirFS(validRoot), ".", func(rel string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || filepath.Ext(rel) != ".zon" {
			return nil
		}
		src, err := os.ReadFile(filepath.Join(validRoot, filepath.FromSlash(rel)))
		if err != nil {
			return err
		}
		dst := filepath.Join(workDir, "valid", filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
			return err
		}
		if err := os.WriteFile(dst, src, 0600); err != nil {
			return err
		}
		fixtures = append(fixtures, rel)
		importPath := "valid/" + rel
		// Zig requires a known float result type for `nan` and `inf` literals.
		if rel == "floats.zon" {
			fmt.Fprintf(&body, "    { const v: [6]f64 = @import(%q); try emit(jw, %q, v); }\n", importPath, rel)
		} else {
			fmt.Fprintf(&body, "    try emit(jw, %q, @import(%q));\n", rel, importPath)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(fixtures) == 0 {
		t.Fatal("no valid fixtures found")
	}
	body.WriteString("}\n")
	if err := os.WriteFile(filepath.Join(workDir, "fixtures.zig"), []byte(body.String()), 0600); err != nil {
		t.Fatal(err)
	}

	out := runWASIGuest(t, filepath.Join(workDir, "import_oracle.zig"))

	var zigDocs map[string]any
	if err := json.Unmarshal(out, &zigDocs); err != nil {
		t.Fatalf("unmarshal Zig JSON: %v\n%s", err, out)
	}

	for _, rel := range fixtures {
		t.Run(rel, func(t *testing.T) {
			src, err := os.ReadFile(filepath.Join(validRoot, filepath.FromSlash(rel)))
			if err != nil {
				t.Fatal(err)
			}
			v, err := zon.Parse(src)
			if err != nil {
				t.Fatalf("zon.Parse: %v", err)
			}
			zigVal, ok := zigDocs[rel]
			if !ok {
				t.Fatalf("missing %q in Zig output", rel)
			}
			goVal := encodeForImportOracle(t, v)
			if diff := cmp.Diff(zigVal, goVal); diff != "" {
				t.Fatalf("decoded JSON (-Zig @import +Go):\n%s", diff)
			}
		})
	}
}

func parseZonFloatBits(t *testing.T, text string) string {
	t.Helper()
	if slices.Contains([]string{"nan", "inf", "-inf"}, text) {
		return text
	}
	// Zig allows hex floats without an explicit p exponent (e.g. 0x1.0); Go requires p0.
	goText := text
	if strings.HasPrefix(strings.TrimPrefix(text, "-"), "0x") && !strings.ContainsAny(text, "pP") {
		goText += "p0"
	}
	n, err := strconv.ParseFloat(goText, 64)
	if err != nil {
		t.Fatal(err)
	}
	return strconv.FormatUint(math.Float64bits(n), 16)
}

func encodeBytesJSON(s string) any {
	if utf8.ValidString(s) {
		return s
	}
	return map[string]any{"base64": base64.StdEncoding.EncodeToString([]byte(s))}
}

func encodeForImportOracle(t *testing.T, v zon.Value) any {
	t.Helper()
	switch v.Kind {
	case zon.Null, zon.Empty:
		return map[string]any{"kind": string(v.Kind), "value": nil}
	case zon.Boolean:
		return map[string]any{"kind": "bool", "value": v.Bool}
	case zon.Integer:
		return map[string]any{"kind": "integer", "value": v.Int.String()}
	case zon.Character:
		// Zig `@import` evaluates character literals as `comptime_int`.
		return map[string]any{"kind": "integer", "value": strconv.Itoa(int(v.Char))}
	case zon.Float:
		return map[string]any{"kind": "float", "value": parseZonFloatBits(t, v.Text)}
	case zon.String, zon.Enum:
		return map[string]any{"kind": string(v.Kind), "value": encodeBytesJSON(v.Text)}
	case zon.Array:
		items := make([]any, len(v.Elements))
		for i, item := range v.Elements {
			items[i] = encodeForImportOracle(t, item)
		}
		return map[string]any{"kind": "array", "value": items}
	case zon.Object:
		fields := make([]any, len(v.Fields))
		for i, f := range v.Fields {
			fields[i] = map[string]any{
				"name":  encodeBytesJSON(f.Name),
				"value": encodeForImportOracle(t, f.Value),
			}
		}
		return map[string]any{"kind": "object", "value": fields}
	default:
		t.Fatalf("unsupported kind %q", v.Kind)
		return nil
	}
}
