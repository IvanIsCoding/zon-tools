package edit

import (
	"strings"
	"testing"
)

func TestEdits(t *testing.T) {
	for _, tc := range []struct {
		name, src, want string
		args            []string
	}{
		{"scalar bytes", "\ufeff.{\r\n\t.a = 0x04, // hi\r\n}", "\ufeff.{\r\n\t.a = 5, // hi\r\n}", []string{"set", ".a", "5"}},
		{"equal integer", ".{.a=0x04}", ".{.a=0x04}", []string{"set", ".a", "4"}},
		{"byte key", `.{.@"\xff"=1}`, `.{.@"\xff"=2}`, []string{"set", `.@"\xff"`, "2"}},
		{"empty root", ".{}", ".{.a = 1}", []string{"set", ".a", "1"}},
		{"empty array", ".{.xs=.{}}", ".{.xs=.{1}}", []string{"add", ".xs", "1"}},
		{"missing array", ".{.a=1}", ".{.a=1, .xs = .{ 2 }}", []string{"add", ".xs", "2"}},
		{"insert with comment", ".{\r\n  .x=1 // explanation\r\n  // footer\r\n}", ".{\r\n  .x=1, // explanation\r\n  .y = 2\r\n  // footer\r\n}", []string{"set", ".y", "2"}},
		{"insert in empty commented", ".{\n    // retain\n}", ".{\n    // retain\n    .a = 1,\n}", []string{"set", ".a", "1"}},
		{"split delimiter", ".{\n .a=1 // a\n // group\n , // a delimiter\n .b=2\n}", ".{\n // group\n .b=2\n}", []string{"remove", ".a"}},
		{"preserve inline CRLF", ".{.a=1, // a\r\n.b=2}", ".{\r\n.b=2}", []string{"remove", ".a"}},
		{"group heading", ".{\n  // libraries\n  .a=1, // first\n  .b=2,\n}", ".{\n  // libraries\n  .b=2,\n}", []string{"remove", ".a"}},
		{"last without trailing comma", ".{\n .a=1, // a\n .b=2 // b\n}", ".{\n .a=1 // a\n}", []string{"remove", ".b"}},
		{"only field", ".{\n .a=1,\n}", ".{\n}", []string{"remove", ".a"}},
		{"ordered batch", ".{.xs=.{1,2,1,3}}", ".{.xs=.{2,5,6}}", []string{"remove", ".xs", "1", "--then", "set", ".xs[1]", "5", "--then", "add", ".xs", "6"}},
		{"array remove all", ".{.xs=.{1,1}}", ".{.xs=.{}}", []string{"remove", ".xs", "1"}},
		{"missing remove", ".{}", ".{}", []string{"remove", ".missing"}},
		{"duplicate add", ".{.xs=.{0x01}}", ".{.xs=.{0x01}}", []string{"add", ".xs", "1"}},
		{"multiline replacement", ".{.a=1}", `.{.a="one\x0atwo"}`, []string{"set", ".a", `\\one
\\two`}},
		{"multiline item", ".{.xs=.{\n  \\\\line\n}}", ".{.xs=.{\n  \\\\line\n  , 2\n}}", []string{"add", ".xs", "2"}},
		{"multiline field", ".{\n  .a = \\\\line\n}", ".{\n  .a = \\\\line\n  , .b = 2\n}", []string{"set", ".b", "2"}},
		{"multiline trailing comma preserved", ".{\n  .a = 1,\n}", ".{\n  .a = 1,\n  .b = 2,\n}", []string{"set", ".b", "2"}},
		{"comment with punctuation in gap", ".{\n  // lead, {brace}\n  .a = 1 // mid, {brace}\n  ,\n}", ".{\n  // lead, {brace}\n  .a = 1 // mid, {brace}\n  ,\n  .b = 2,\n}", []string{"set", ".b", "2"}},
		{"remove inline first with spacing", ".{.xs=.{ 1, 2 }}", ".{.xs=.{ 2 }}", []string{"remove", ".xs", "1"}},
		{"remove line with trailing spaces", ".{\n  .a = 1,   \n  .b = 2,\n}", ".{\n  .b = 2,\n}", []string{"remove", ".a"}},
		{"remove before commented next entry", ".{\n  .a = 1,\n  .b = 2, // keep\n}", ".{\n  .b = 2, // keep\n}", []string{"remove", ".a"}},
		{"remove value from empty array", ".{.xs=.{}}", ".{.xs=.{}}", []string{"remove", ".xs", "1"}},
		{"inline trailing comma", ".{ .a = 1, }", ".{ .a = 1, .b = 2, }", []string{"set", ".b", "2"}},
		{"inline remove trailing spaces", ".{ .a = 1,   .b = 2 }", ".{ .a = 1 }", []string{"remove", ".b"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := Apply([]byte(tc.src), tc.args)
			if err != nil || string(out) != tc.want {
				t.Fatalf("got %q, %v; want %q", out, err, tc.want)
			}
		})
	}
}

func TestRejectedInputs(t *testing.T) {
	const manifest = ".{\r\n  .version = 0x01, // keep spelling\r\n  .paths = .{ \"src\" },\r\n}"
	for _, tc := range []struct {
		name       string
		args       []string
		diagnostic string
	}{
		{"unknown verb", []string{"rename", ".version"}, "rename .version: unknown verb"},
		{"missing value", []string{"set", ".version"}, "set .version: unexpected argument count"},
		{"empty path", []string{"remove", ""}, "empty path"},
		{"malformed path", []string{"remove", ".paths[-1]"}, "invalid path"},
		{"invalid quoted identifier", []string{"remove", `.@"\q"`}, "invalid escape"},
		{"overflowing index", []string{"remove", ".paths[18446744073709551616]"}, "out of range"},
		{"past last element", []string{"remove", ".paths[1]"}, "array index 1 out of range"},
		{"field on scalar", []string{"set", ".version.major", "2"}, "expected object, found integer"},
		{"invalid literal", []string{"set", ".version", `"unterminated`}, "set .version: zon:"},
		{"add to scalar", []string{"add", ".version", "2"}, "add .version: expected array"},
		{"remove value from scalar", []string{"remove", ".version", "1"}, "remove .version: expected array"},
		{"too many remove args", []string{"remove", ".paths", "1", "2"}, "remove .paths: unexpected argument count"},
		{"leading then", []string{"--then", "set", ".version", "2"}, "expected VERB PATH"},
		{"incomplete batch", []string{"set", ".version", "2", "--then"}, "expected VERB PATH"},
		{"invalid second edit", []string{"set", ".version", "2", "--then", "remove", ".paths[1]"}, "remove .paths[1]: array index 1 out of range"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := []byte(manifest)
			out, err := Apply(src, tc.args)
			if err == nil || !strings.Contains(err.Error(), tc.diagnostic) {
				t.Fatalf("got error %v, want diagnostic containing %q", err, tc.diagnostic)
			}
			if out != nil || string(src) != manifest {
				t.Fatalf("failed edit returned %q and left source %q", out, src)
			}
		})
	}
	t.Run("invalid source", func(t *testing.T) {
		if _, err := Apply([]byte(".{"), []string{"set", ".a", "1"}); err == nil {
			t.Fatal("Apply accepted invalid ZON source")
		}
	})
}
