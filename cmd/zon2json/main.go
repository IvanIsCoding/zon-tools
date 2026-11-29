// Command zon2json emits a lossless JSON document for one ZON input.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"unicode/utf8"

	"github.com/IvanIsCoding/go-zon/pkg/zon"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("zon2json", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { fmt.Fprintln(stderr, "Usage: zon2json [FILE|-]") }
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if flags.NArg() > 1 {
		flags.Usage()
		return 2
	}
	path := flags.Arg(0)
	var src []byte
	var err error
	if flags.NArg() == 0 || path == "-" {
		path = "<stdin>"
		src, err = io.ReadAll(stdin)
	} else {
		src, err = os.ReadFile(path)
	}
	if err != nil {
		fmt.Fprintln(stderr, "zon2json:", err)
		return 1
	}
	v, err := zon.Parse(src)
	if err != nil {
		fmt.Fprintf(stderr, "zon2json: %s: %v\n", path, err)
		return 1
	}
	output := document{
		Source: string(src),
		Root:   encode(v),
	}
	if err := json.NewEncoder(stdout).Encode(output); err != nil {
		fmt.Fprintln(stderr, "zon2json:", err)
		return 1
	}
	return 0
}

type document struct {
	Source string `json:"source"`
	Root   node   `json:"root"`
}

type node struct {
	Kind  zon.Kind `json:"kind"`
	Value any      `json:"value"`
}

type field struct {
	Name  any  `json:"name"`
	Value node `json:"value"`
}

type base64Bytes struct {
	Base64 []byte `json:"base64"`
}

// encoding/json replaces invalid UTF-8 in strings. Use its base64 encoding
// for byte slices when representing those values or field names.
func byteText(s string) any {
	if utf8.ValidString(s) {
		return s
	}
	return base64Bytes{Base64: []byte(s)}
}

func encode(v zon.Value) node {
	n := node{Kind: v.Kind}
	switch v.Kind {
	case zon.Null, zon.Empty:
	case zon.Boolean:
		n.Value = v.Bool
	case zon.Integer:
		n.Value = v.Int.String()
	case zon.Float:
		n.Value = v.Text
	case zon.Character:
		n.Value = int(v.Char)
	case zon.String, zon.Enum:
		n.Value = byteText(v.Text)
	case zon.Array:
		items := make([]node, len(v.Elements))
		for i, item := range v.Elements {
			items[i] = encode(item)
		}
		n.Value = items
	case zon.Object:
		fields := make([]field, len(v.Fields))
		for i, f := range v.Fields {
			fields[i] = field{Name: byteText(f.Name), Value: encode(f.Value)}
		}
		n.Value = fields
	default:
		panic(fmt.Sprintf("zon2json: unsupported value kind %q", v.Kind))
	}
	return n
}
