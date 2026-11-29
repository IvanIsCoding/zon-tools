package edit

import "testing"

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
		{"multiline item", ".{.xs=.{\n  \\\\line\n}}", ".{.xs=.{\n  \\\\line\n  , 2\n}}", []string{"add", ".xs", "2"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := Apply([]byte(tc.src), tc.args)
			if err != nil || string(out) != tc.want {
				t.Fatalf("got %q, %v; want %q", out, err, tc.want)
			}
		})
	}
}
