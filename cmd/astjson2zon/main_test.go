package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/IvanIsCoding/zon2json-go/internal/testcorpus"
	zon "github.com/IvanIsCoding/zon2json-go/zonlib"
	"github.com/IvanIsCoding/zon2json-go/zonlib/astjson"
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
		`{"kind":"enum","value":""}`, `{"kind":"character","value":55296}`,
		`{"kind":"object","value":[{"name":"x","value":{"kind":"null","value":null}},{"name":"x","value":{"kind":"empty","value":null}}]}`,
		`{"kind":"bool","value":true} {}`, `{"kind":"unknown","value":null}`,
	} {
		var out, diag bytes.Buffer
		if code := run(nil, strings.NewReader(input), &out, &diag); code == 0 || out.Len() != 0 || diag.Len() == 0 {
			t.Fatalf("accepted %s", input)
		}
	}
}
