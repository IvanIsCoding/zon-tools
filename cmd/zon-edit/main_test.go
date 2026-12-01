package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestManifest(t *testing.T) {
	src, err := os.ReadFile("../../testdata/valid/manifests/toolbox/build.zig.zon")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "build.zig.zon")
	if err := os.WriteFile(path, src, 0640); err != nil {
		t.Fatal(err)
	}
	var diag bytes.Buffer
	invoke := func(args ...string) int { return run(append([]string{"--file", path}, args...), io.Discard, &diag) }
	read := func() string {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	const dep = `.dependencies.@"wire-format"`
	if invoke("set", dep+".url", `"new"`, "--then", "set", ".typo.hash", `"bad"`) == 0 || read() != string(src) {
		t.Fatal("failed batch wrote manifest")
	}
	for i := 0; i < 2; i++ {
		if invoke("set", dep+".url", `"new"`, "--then", "set", dep+".hash", `"hash"`, "--then", "add", ".paths", `"docs"`) != 0 {
			t.Fatal(diag.String())
		}
	}
	want := strings.NewReplacer("https://example.org/codec/archive/v0.0.0.tar.gz", "new", "codec-0.0.0-f1TsMLQ9AADsNCjypLj2ndLsvcSlAdPsdaosll7LmJoD", "hash", `"LICENSE" }`, `"LICENSE", "docs" }`).Replace(string(src))
	if got := read(); got != want {
		t.Fatalf("got %s", got)
	}
	fi, err := os.Stat(path)
	if err != nil || fi.Mode().Perm() != 0640 {
		t.Fatalf("mode: %v %v", fi, err)
	}
}

func TestExplicitFileRequired(t *testing.T) {
	for _, args := range [][]string{{"set", ".version", `"1"`}, {"--file=", "set", ".version", `"1"`}} {
		var diag bytes.Buffer
		if code := run(args, io.Discard, &diag); code != 2 || !strings.Contains(diag.String(), "--file") {
			t.Fatalf("args %q: exit %d, stderr %q", args, code, diag.String())
		}
	}
}

func TestCLIErrors(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		name     string
		args     []string
		wantCode int
	}{
		{"help", []string{"-h"}, 0},
		{"unknown flag", []string{"-unknown"}, 2},
		{"missing file", []string{"--file", filepath.Join(dir, "absent.zon"), "set", ".a", "1"}, 1},
		{"directory target", []string{"--file", dir, "set", ".a", "1"}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var diag bytes.Buffer
			if code := run(tc.args, io.Discard, &diag); code != tc.wantCode || diag.Len() == 0 {
				t.Fatalf("code=%d (want %d) stderr=%q", code, tc.wantCode, diag.String())
			}
		})
	}
}
