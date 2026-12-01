// Command zon2json converts one ZON document into typed AST JSON.
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	zon "github.com/IvanIsCoding/zon-tools/zonlib"
	"github.com/IvanIsCoding/zon-tools/zonlib/astjson"
)

const version = "0.0.3"

func main() { os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)) }

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("zon2json", flag.ContinueOnError)
	flags.SetOutput(stderr)
	showVersion := flags.Bool("version", false, "print version and exit")
	flags.Usage = func() { fmt.Fprintln(stderr, "Usage: zon2json --version\n       zon2json [FILE|-]") }
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *showVersion {
		fmt.Fprintln(stdout, flags.Name(), version)
		return 0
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
	out, err := astjson.Marshal(v)
	if err != nil {
		fmt.Fprintf(stderr, "zon2json: %s: %v\n", path, err)
		return 1
	}
	var buf bytes.Buffer
	buf.Grow(len(out) + 1)
	buf.Write(out)
	buf.WriteByte('\n')
	if _, err := buf.WriteTo(stdout); err != nil {
		fmt.Fprintln(stderr, "zon2json:", err)
		return 1
	}
	return 0
}
