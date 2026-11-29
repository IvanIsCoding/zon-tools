// Command zonq selects typed ZON values using a read-only subset of jq filters.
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

func main() { os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)) }

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("zonq", flag.ContinueOnError)
	flags.SetOutput(stderr)
	asJSON := flags.Bool("json", false, "emit one zon2json typed JSON node per result")
	var raw bool
	flags.BoolVar(&raw, "raw-output", false, "write selected strings as raw bytes followed by a newline")
	flags.BoolVar(&raw, "r", false, "alias for --raw-output")
	flags.Usage = func() {
		fmt.Fprintln(stderr, "Usage: zonq [--json | -r | --raw-output] FILTER [FILE|-]")
		fmt.Fprintln(stderr, `Filters: .  .field  .["field-name"]  .[0]  .[]  and pipes (|)`)
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if flags.NArg() < 1 || flags.NArg() > 2 {
		flags.Usage()
		return 2
	}
	if raw && *asJSON {
		fmt.Fprintln(stderr, "zonq: choose either --json or --raw-output")
		return 2
	}
	q, err := astjson.CompileQuery(flags.Arg(0))
	if err != nil {
		fmt.Fprintln(stderr, "zonq:", err)
		return 2
	}
	path := flags.Arg(1)
	var src []byte
	if flags.NArg() == 1 || path == "-" {
		path = "<stdin>"
		src, err = io.ReadAll(stdin)
	} else {
		src, err = os.ReadFile(path)
	}
	if err == nil {
		render := astjson.Render
		switch {
		case raw:
			render = renderRaw
		case *asJSON:
			render = nil
		}
		err = selectValues(src, q, render, stdout)
	}
	if err != nil {
		fmt.Fprintf(stderr, "zonq: %s: %v\n", path, err)
		return 1
	}
	return 0
}

func selectValues(src []byte, q *astjson.Query, render func([]byte) ([]byte, error), stdout io.Writer) error {
	v, err := zon.Parse(src)
	if err != nil {
		return err
	}
	results, err := q.Select(v)
	if err != nil {
		return err
	}
	var out bytes.Buffer
	for _, result := range results {
		data := []byte(result)
		if render != nil {
			data, err = render(data)
			if err != nil {
				return err
			}
		}
		out.Write(data)
		out.WriteByte('\n')
	}
	_, err = out.WriteTo(stdout)
	return err
}

func renderRaw(data []byte) ([]byte, error) {
	v, err := astjson.Unmarshal(data)
	if err != nil {
		return nil, err
	}
	if v.Kind == zon.String {
		return []byte(v.Text), nil
	}
	return []byte(zon.Format(v)), nil
}
