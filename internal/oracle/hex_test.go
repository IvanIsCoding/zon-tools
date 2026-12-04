package oracle_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestZonqHexOracle(t *testing.T) {
	dir := t.TempDir()
	samples := filepath.Join(dir, "samples.zon")
	if err := os.WriteFile(samples, []byte(`.{ "", "café", "\x00\x0f\xab\xff" }`), 0600); err != nil {
		t.Fatal(err)
	}
	// Take the expected package ID from the dependency's own fingerprint.
	// zonq must recover those bytes independently from the parent's encoded hash.
	codec, err := os.ReadFile("../../testdata/valid/manifests/codec/build.zig.zon")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "codec.zon"), codec, 0600); err != nil {
		t.Fatal(err)
	}
	const reference = `const std = @import("std");

pub fn main(init: std.process.Init) !void {
    var buf: [256]u8 = undefined;
    var stdout = std.Io.File.stdout().writerStreaming(init.io, &buf);
    const samples: []const []const u8 = @import("samples.zon");
    for (samples) |sample| try stdout.interface.print("{x}\n", .{sample});

    const fingerprint: u64 = @import("codec.zon").fingerprint;
    var id: [4]u8 = undefined;
    std.mem.writeInt(u32, &id, @truncate(fingerprint), .little);
    try stdout.interface.print("{x}\n", .{&id});
    try stdout.interface.print("{d}\n", .{fingerprint});
    try stdout.interface.flush();
}
`
	guest := filepath.Join(dir, "hex.zig")
	if err := os.WriteFile(guest, []byte(reference), 0600); err != nil {
		t.Fatal(err)
	}
	want := runWASIGuest(t, guest)

	var got strings.Builder
	for _, args := range [][]string{
		{".[] | hex", samples},
		{`.dependencies["wire-format"].hash[-44:] | base64decode | .[:4] | hex`, "testdata/valid/manifests/toolbox/build.zig.zon"},
		{`.dependencies["wire-format"].hash | bit_or(split("-")[0] | crc32 | shl(32); .[-44:] | base64decode | .[:4] | u32le)`, "testdata/valid/manifests/toolbox/build.zig.zon"},
	} {
		cmd := exec.Command("go", append([]string{"run", "./cmd/zonq", "-r"}, args...)...)
		cmd.Dir = "../.."
		cmd.Stdout = &got
		var diag strings.Builder
		cmd.Stderr = &diag
		if err := cmd.Run(); err != nil {
			t.Fatalf("zonq %q: %v\n%s", args, err, diag.String())
		}
	}
	if got.String() != string(want) {
		t.Fatalf("hex output differs:\n Zig %q\nzonq %q", want, got.String())
	}
}
