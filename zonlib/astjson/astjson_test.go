package astjson

import (
	"strings"
	"testing"

	zon "github.com/IvanIsCoding/zon-tools/zonlib"
)

func TestMarshalErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		val  zon.Value
	}{
		{"zero kind", zon.Value{}},
		{"unsupported kind", zon.Value{Kind: zon.Kind("bogus")}},
		{"nil integer", zon.Value{Kind: zon.Integer}},
		{"invalid array element", zon.Value{Kind: zon.Array, Elements: []zon.Value{{}}}},
		{"invalid object field", zon.Value{Kind: zon.Object, Fields: []zon.Field{{Name: "a"}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Marshal(tc.val); err == nil {
				t.Fatalf("Marshal(%+v) succeeded, want error", tc.val)
			}
		})
	}
	if _, err := MarshalField("bad", zon.Value{}); err == nil {
		t.Fatal("MarshalField with invalid value succeeded, want error")
	}
}

func TestUnmarshalErrors(t *testing.T) {
	deep := strings.Repeat(`{"kind":"array","value":[`, 1026) +
		`{"kind":"null","value":null}` +
		strings.Repeat(`]}`, 1026)

	for _, tc := range []struct {
		name string
		src  []byte
	}{
		{"invalid utf-8", []byte{0xff}},
		{"malformed json", []byte("{")},
		{"non-string base64", []byte(`{"kind":"string","value":{"base64":123}}`)},
		{"missing value key", []byte(`{"kind":"null"}`)},
		{"extra node key", []byte(`{"kind":"null","value":null,"extra":1}`)},
		{"nesting limit", []byte(deep)},
		{"non-array payload for array", []byte(`{"kind":"array","value":123}`)},
		{"invalid array child", []byte(`{"kind":"array","value":[{"kind":"unknown","value":null}]}`)},
		{"invalid object child", []byte(`{"kind":"object","value":[{"name":"a","value":{"kind":"unknown","value":null}}]}`)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Unmarshal(tc.src); err == nil {
				t.Fatalf("Unmarshal(%s) succeeded, want error", tc.name)
			}
		})
	}
}

func TestQueryErrors(t *testing.T) {
	if _, err := CompileQuery("(1 + 2) | .a"); err == nil {
		t.Fatal("CompileQuery accepted unsupported left side of pipe")
	}
	q, err := CompileQuery(".")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.Select(zon.Value{}); err == nil {
		t.Fatal("Select accepted invalid zon.Value")
	}
	if _, err := CompileQuery("keys(1)"); err == nil {
		t.Fatal("CompileQuery accepted keys with argument")
	}
}

func TestQueryKeys(t *testing.T) {
	v, err := zon.Parse([]byte(`.{ .z = 1, .@"\xff" = 2, .a = 3 }`))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		filter string
		want   []string
	}{
		{"keys_unsorted[]", []string{
			`{"kind":"string","value":"z"}`,
			`{"kind":"string","value":{"base64":"/w=="}}`,
			`{"kind":"string","value":"a"}`,
		}},
		{"keys[]", []string{
			`{"kind":"string","value":"a"}`,
			`{"kind":"string","value":"z"}`,
			`{"kind":"string","value":{"base64":"/w=="}}`,
		}},
	} {
		q, err := CompileQuery(tc.filter)
		if err != nil {
			t.Fatalf("%s: %v", tc.filter, err)
		}
		got, err := q.Select(v)
		if err != nil {
			t.Fatalf("%s: %v", tc.filter, err)
		}
		if len(got) != len(tc.want) {
			t.Fatalf("%s: got %d results, want %d", tc.filter, len(got), len(tc.want))
		}
		for i := range got {
			if string(got[i]) != tc.want[i] {
				t.Errorf("%s[%d]: got %s, want %s", tc.filter, i, got[i], tc.want[i])
			}
		}
	}

	arr, err := zon.Parse([]byte(`.{ "x", "y" }`))
	if err != nil {
		t.Fatal(err)
	}
	q, err := CompileQuery("keys[]")
	if err != nil {
		t.Fatal(err)
	}
	got, err := q.Select(arr)
	if err != nil || len(got) != 2 || string(got[0]) != `{"kind":"integer","value":"0"}` || string(got[1]) != `{"kind":"integer","value":"1"}` {
		t.Fatalf("array keys: got %v, %v", got, err)
	}

	empty, err := zon.Parse([]byte(".{}"))
	if err != nil {
		t.Fatal(err)
	}
	if res, err := q.Select(empty); err != nil || len(res) != 0 {
		t.Fatalf("empty keys[]: got %v, %v", res, err)
	}
	scalar, err := zon.Parse([]byte("42"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.Select(scalar); err == nil || !strings.Contains(err.Error(), "cannot get keys of integer") {
		t.Fatalf("scalar keys: got %v", err)
	}
}

func TestQueryToEntries(t *testing.T) {
	v, err := zon.Parse([]byte(`.{ .@"\xff" = 1, .a = .blue }`))
	if err != nil {
		t.Fatal(err)
	}
	q, err := CompileQuery("to_entries[]")
	if err != nil {
		t.Fatal(err)
	}
	got, err := q.Select(v)
	if err != nil || len(got) != 2 {
		t.Fatalf("object to_entries[]: got %v, %v", got, err)
	}
	want := []string{
		`{"kind":"object","value":[{"name":"key","value":{"kind":"string","value":{"base64":"/w=="}}},{"name":"value","value":{"kind":"integer","value":"1"}}]}`,
		`{"kind":"object","value":[{"name":"key","value":{"kind":"string","value":"a"}},{"name":"value","value":{"kind":"enum","value":"blue"}}]}`,
	}
	for i := range want {
		if string(got[i]) != want[i] {
			t.Errorf("entry[%d]: got %s, want %s", i, got[i], want[i])
		}
	}

	arr, err := zon.Parse([]byte(`.{ "x" }`))
	if err != nil {
		t.Fatal(err)
	}
	got, err = q.Select(arr)
	if err != nil || len(got) != 1 || string(got[0]) != `{"kind":"object","value":[{"name":"key","value":{"kind":"integer","value":"0"}},{"name":"value","value":{"kind":"string","value":"x"}}]}` {
		t.Fatalf("array to_entries[]: got %v, %v", got, err)
	}

	empty, err := zon.Parse([]byte(".{}"))
	if err != nil {
		t.Fatal(err)
	}
	if res, err := q.Select(empty); err != nil || len(res) != 0 {
		t.Fatalf("empty to_entries[]: got %v, %v", res, err)
	}

	scalar, err := zon.Parse([]byte("null"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.Select(scalar); err == nil || !strings.Contains(err.Error(), "cannot convert null to entries") {
		t.Fatalf("scalar to_entries: got %v", err)
	}
}

func TestQueryCollect(t *testing.T) {
	if _, err := CompileQuery("[.x | length]"); err == nil {
		t.Fatal("CompileQuery accepted unsupported inner filter in [...]")
	}
	v, err := zon.Parse([]byte(`.{ .a = 1, .b = 2 }`))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		filter string
		want   string
	}{
		{"[]", `{"kind":"empty","value":null}`},
		{"[.[]]", `{"kind":"array","value":[{"kind":"integer","value":"1"},{"kind":"integer","value":"2"}]}`},
		{"[.[]][1]", `{"kind":"integer","value":"2"}`},
	} {
		q, err := CompileQuery(tc.filter)
		if err != nil {
			t.Fatalf("%s: %v", tc.filter, err)
		}
		got, err := q.Select(v)
		if err != nil || len(got) != 1 || string(got[0]) != tc.want {
			t.Fatalf("%s: got %v, %v; want %s", tc.filter, got, err, tc.want)
		}
	}
	empty, err := zon.Parse([]byte(".{}"))
	if err != nil {
		t.Fatal(err)
	}
	q, err := CompileQuery("[.[]]")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := q.Select(empty); err != nil || len(got) != 1 || string(got[0]) != `{"kind":"empty","value":null}` {
		t.Fatalf("empty [.[]]: got %v, %v", got, err)
	}
	scalar, err := zon.Parse([]byte("1"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.Select(scalar); err == nil {
		t.Fatal("[.[]] on scalar succeeded, want error")
	}
}

func TestQueryBuildObject(t *testing.T) {
	for _, bad := range []string{
		`{ (.a): 1 }`,
		`{ $a }`,
		`{ "a\(.)": .a }`,
		`{ "": .a }`,
		`{ a: .a, a: .b }`,
		`{ a: (.a | length) }`,
	} {
		if _, err := CompileQuery(bad); err == nil {
			t.Errorf("CompileQuery(%q) succeeded, want error", bad)
		}
	}

	v, err := zon.Parse([]byte(`.{ .name = .toolbox, .version = "1.2.0", .@"wire-format" = true, .xs = .{ 1, 2 } }`))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		filter string
		want   string
	}{
		{"{}", `{"kind":"empty","value":null}`},
		{`{ name, "wire-format", ver: .version }`, `{"kind":"object","value":[{"name":"name","value":{"kind":"enum","value":"toolbox"}},{"name":"wire-format","value":{"kind":"bool","value":true}},{"name":"ver","value":{"kind":"string","value":"1.2.0"}}]}`},
		{`{ a: .xs } | .a[1]`, `{"kind":"integer","value":"2"}`},
	} {
		q, err := CompileQuery(tc.filter)
		if err != nil {
			t.Fatalf("%s: %v", tc.filter, err)
		}
		got, err := q.Select(v)
		if err != nil || len(got) != 1 || string(got[0]) != tc.want {
			t.Fatalf("%s: got %v, %v; want %s", tc.filter, got, err, tc.want)
		}
	}

	multi, err := CompileQuery(`{ x: .xs[] }`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := multi.Select(v); err == nil || !strings.Contains(err.Error(), "produced 2 values") {
		t.Fatalf("multi-value field: got %v", err)
	}

	badEval, err := CompileQuery(`{ x: .name[] }`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := badEval.Select(v); err == nil {
		t.Fatal("object field eval error succeeded, want error")
	}
}
