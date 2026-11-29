package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestLosslessDocument(t *testing.T) {
	src := "// comment\r\n" + `.{.kind=.{null,false,'x',120,"x",.x,9007199254740993,-0.0,nan,inf,-inf,.{}},.@"\xff"="\xff\x00"}` + "\n"
	const want = `{"kind":"object","value":[{"name":"kind","value":{"kind":"array","value":[
	{"kind":"null","value":null},{"kind":"bool","value":false},{"kind":"character","value":120},
	{"kind":"integer","value":"120"},{"kind":"string","value":"x"},{"kind":"enum","value":"x"},
	{"kind":"integer","value":"9007199254740993"},{"kind":"float","value":"-0.0"},
	{"kind":"float","value":"nan"},{"kind":"float","value":"inf"},{"kind":"float","value":"-inf"},
	{"kind":"empty","value":null}]}},{"name":{"base64":"/w=="},"value":{"kind":"string","value":{"base64":"/wA="}}}]}`
	path := filepath.Join(t.TempDir(), "build.zig.zon")
	if err := os.WriteFile(path, []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{nil, {"-"}, {path}} {
		var out, diag bytes.Buffer
		if code := run(args, strings.NewReader(src), &out, &diag); code != 0 {
			t.Fatal(code, diag.String())
		}
		var doc struct {
			Source string
			Root   any
		}
		var expected any
		if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(want), &expected); err != nil {
			t.Fatal(err)
		}
		if doc.Source != src || !reflect.DeepEqual(doc.Root, expected) {
			t.Fatal(out.String())
		}
	}
}

func TestErrors(t *testing.T) {
	cases := []struct {
		name     string
		args     []string
		wantCode int
	}{
		{"invalid stdin", nil, 1},
		{"missing file", []string{"absent.zon"}, 1},
		{"extra arguments", []string{"one", "two"}, 2},
		{"unknown flag", []string{"-unknown"}, 2},
		{"help flag", []string{"-h"}, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out, diag bytes.Buffer
			code := run(tc.args, strings.NewReader(".{"), &out, &diag)
			if code != tc.wantCode || out.Len() != 0 || diag.Len() == 0 {
				t.Fatalf("code=%d (want %d) stdout=%q stderr=%q", code, tc.wantCode, out.String(), diag.String())
			}
		})
	}
	t.Run("stdout write failure", func(t *testing.T) {
		var diag bytes.Buffer
		if code := run(nil, strings.NewReader("true"), errWriter{}, &diag); code != 1 || diag.Len() == 0 {
			t.Fatalf("code=%d stderr=%q", code, diag.String())
		}
	})
}

type errWriter struct{}

func (errWriter) Write([]byte) (int, error) {
	return 0, errors.New("write failed")
}
