// Package oracle tests the public Go parser against Zig compiled to Wasm.
package oracle_test

import (
	"context"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/IvanIsCoding/go-zon/internal/testcorpus"
	"github.com/IvanIsCoding/go-zon/pkg/zon"
	"github.com/google/go-cmp/cmp"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
)

type event struct{ Kind, Data string }

func buildGuest(t *testing.T) []byte {
	t.Helper()
	version, err := exec.Command("zig", "version").Output()
	if err != nil {
		t.Fatalf("zig version: %v", err)
	}
	if strings.TrimSpace(string(version)) != "0.17.1" {
		t.Fatalf("oracle requires Zig 0.17.1, found %s", version)
	}
	path := filepath.Join(t.TempDir(), "oracle.wasm")
	cmd := exec.Command("zig", "build-exe", "guest/oracle.zig", "-target", "wasm32-freestanding", "-O", "ReleaseSafe", "-fno-entry", "-rdynamic", "-femit-bin="+path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build Wasm guest: %v\n%s", err, out)
	}
	wasm, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return wasm
}

func TestZigOracle(t *testing.T) {
	ctx := context.Background()
	rt := wazero.NewRuntime(ctx)
	defer rt.Close(ctx)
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
	mod, err := rt.CompileModule(ctx, buildGuest(t))
	if err != nil {
		t.Fatal(err)
	}
	testcorpus.Run(t, "../../testdata", func(t *testing.T, src []byte, valid bool) {
		events = nil
		m, err := rt.InstantiateModule(ctx, mod, wazero.NewModuleConfig())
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
		value, err := zon.Parse(src)
		if result[0] > 1 || (result[0] == 1) != valid || (err == nil) != valid {
			t.Fatalf("want valid=%t, Zig status=%d, Go error=%v", valid, result[0], err)
		}
		if valid {
			var goEvents []event
			visit(t, value, &goEvents)
			if diff := cmp.Diff(events, goEvents); diff != "" {
				t.Fatalf("decoded values (-Zig +Go):\n%s", diff)
			}
		}
	})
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
		e.Data = v.Text
		if !slices.Contains([]string{"nan", "inf", "-inf"}, v.Text) {
			n, err := strconv.ParseFloat(v.Text, 64)
			if err != nil {
				t.Fatal(err)
			}
			e.Data = strconv.FormatUint(math.Float64bits(n), 16)
		}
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
