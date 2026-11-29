package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/IvanIsCoding/zon-tools/internal/testcorpus"
	zon "github.com/IvanIsCoding/zon-tools/zonlib"
	"github.com/IvanIsCoding/zon-tools/zonlib/astjson"
)

func TestCorpus(t *testing.T) {
	testcorpus.Run(t, "../../testdata", func(t *testing.T, src []byte, valid bool) {
		value, err := zon.Parse(src)
		doc, docErr := zon.ParseDocument(src)
		if !valid {
			if err == nil || docErr == nil || err.Error() != docErr.Error() {
				t.Fatalf("diagnostics %v and %v", err, docErr)
			}
			return
		}
		if err != nil || docErr != nil {
			t.Fatalf("parse: %v, %v", err, docErr)
		}
		original := bytes.Clone(src)
		clear(src)
		if !bytes.Equal(doc.Bytes(), original) {
			t.Fatal("document lost source bytes")
		}
		ast, err := astjson.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		var out, diag bytes.Buffer
		if code := run([]string{"-"}, bytes.NewReader(ast), &out, &diag); code != 0 {
			t.Fatal(diag.String())
		}
		rendered, err := zon.ParseDocument(out.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		if len(rendered.Comments) != 0 {
			t.Fatalf("unexpected comment in %q", out.String())
		}
		again, err := astjson.Marshal(rendered.Root)
		if err != nil || !bytes.Equal(ast, again) {
			t.Fatalf("round trip mismatch: %s (%v)", again, err)
		}
	})
}

func TestInvalidAST(t *testing.T) {
	for _, input := range []string{
		`{"kind":"array","value":[]}`, `{"kind":"integer","value":42}`,
		`{"kind":"float","value":"1.2 // comment"}`, `{"kind":"string","value":{"base64":"" ,"extra":0}}`,
		`{"kind":"enum","value":""}`, `{"kind":"character","value":1114112}`,
		`{"kind":"object","value":[{"name":"x","value":{"kind":"null","value":null}},{"name":"x","value":{"kind":"empty","value":null}}]}`,
		`{"kind":"bool","value":true} {}`, `{"kind":"unknown","value":null}`,
	} {
		var out, diag bytes.Buffer
		if code := run(nil, strings.NewReader(input), &out, &diag); code == 0 || out.Len() != 0 || diag.Len() == 0 {
			t.Fatalf("accepted %s", input)
		}
	}
}

func TestCLI(t *testing.T) {
	path := filepath.Join(t.TempDir(), "doc.json")
	if err := os.WriteFile(path, []byte(`{"kind":"null","value":null}`), 0600); err != nil {
		t.Fatal(err)
	}
	var out, diag bytes.Buffer
	if code := run([]string{path}, strings.NewReader(""), &out, &diag); code != 0 || out.String() != "null\n" {
		t.Fatalf("file input: code=%d out=%q diag=%q", code, out.String(), diag.String())
	}
	for _, tc := range []struct {
		name     string
		args     []string
		wantCode int
	}{
		{"help", []string{"-h"}, 0},
		{"unknown flag", []string{"-unknown"}, 2},
		{"extra args", []string{"a", "b"}, 2},
		{"missing file", []string{"absent.json"}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, diag bytes.Buffer
			if code := run(tc.args, strings.NewReader(""), &out, &diag); code != tc.wantCode || out.Len() != 0 || diag.Len() == 0 {
				t.Fatalf("code=%d (want %d) out=%q diag=%q", code, tc.wantCode, out.String(), diag.String())
			}
		})
	}
	t.Run("stdout write failure", func(t *testing.T) {
		var diag bytes.Buffer
		if code := run(nil, strings.NewReader(`{"kind":"null","value":null}`), errWriter{}, &diag); code != 1 || diag.Len() == 0 {
			t.Fatalf("code=%d diag=%q", code, diag.String())
		}
	})
}

type errWriter struct{}

func (errWriter) Write([]byte) (int, error) {
	return 0, errors.New("write failed")
}
