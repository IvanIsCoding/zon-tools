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

const version = "0.0.3"

func main() { os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)) }

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("zonq", flag.ContinueOnError)
	flags.SetOutput(stderr)
	showVersion := flags.Bool("version", false, "print version and exit")
	format := flags.String("format", "", "output format: zon, json, raw, plain, or ident")
	asJSON := flags.Bool("json", false, "shorthand for --format=json (emit one zon2json typed JSON node per result)")
	var exitStatus bool
	flags.BoolVar(&exitStatus, "exit-status", false, "exit 0 for a truthy last result, 1 for false or null, 4 for no results, 2 for usage or filter errors, and 5 for processing errors")
	flags.BoolVar(&exitStatus, "e", false, "alias for --exit-status")
	var nullOutput bool
	flags.BoolVar(&nullOutput, "null-output", false, "terminate each result with NUL (rejects embedded NUL bytes in rendered output)")
	flags.BoolVar(&nullOutput, "0", false, "alias for --null-output")
	var raw bool
	flags.BoolVar(&raw, "raw-output", false, "shorthand for --format=raw (write selected strings as raw bytes)")
	flags.BoolVar(&raw, "r", false, "alias for --raw-output")
	flags.Usage = func() {
		fmt.Fprintln(stderr, "Usage: zonq [-0 | --null-output] [-e | --exit-status] [--format=zon|json|raw|plain|ident | --json | -r | --raw-output] FILTER [FILE|-]")
		fmt.Fprintln(stderr, `Filters: .  .field  .["field-name"]  .[0]  .[]  [...]  {...}  keys  keys_unsorted  to_entries  has(key)  select(predicate)  base64decode  hex  crc32  u32le  shl(bits)  shr(bits)  bit_or(a;b)  byte slices (.[start:end])  split("separator")  optional access (.field?  .[0]?  .[]?)  pipes (|)  comma (.name, .version)  booleans (and, or, not)`)
		fmt.Fprintln(stderr, `Example: .dependencies[] | select(has("url") and (.lazy | not)) | .url`)
		fmt.Fprintln(stderr, "crc32 computes IEEE CRC-32 over string bytes. u32le reads four little-endian bytes. Shifts and bit_or use unsigned 64-bit integers.")
		flags.PrintDefaults()
	}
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
	if flags.NArg() < 1 || flags.NArg() > 2 {
		flags.Usage()
		return 2
	}
	mode, ok := resolveFormat(*format, *asJSON, raw, stderr)
	if !ok {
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
	terminator := byte('\n')
	if nullOutput {
		terminator = 0
	}
	var status int
	if err == nil {
		status, err = selectValues(src, q, mode, stdout, exitStatus, terminator)
	}
	if err != nil {
		fmt.Fprintf(stderr, "zonq: %s: %v\n", path, err)
		if exitStatus {
			return 5
		}
		return 1
	}
	return status
}

func resolveFormat(format string, asJSON, raw bool, stderr io.Writer) (string, bool) {
	modes := make([]string, 0, 3)
	if format != "" {
		modes = append(modes, format)
	}
	if asJSON {
		modes = append(modes, "json")
	}
	if raw {
		modes = append(modes, "raw")
	}
	if len(modes) > 1 {
		fmt.Fprintln(stderr, "zonq: choose only one of --format, --json, or --raw-output")
		return "", false
	}
	mode := "zon"
	if len(modes) == 1 {
		mode = modes[0]
	}
	switch mode {
	case "zon", "json", "raw", "plain", "ident":
		return mode, true
	default:
		fmt.Fprintf(stderr, "zonq: unknown format %q (expected zon, json, raw, plain, or ident)\n", mode)
		return "", false
	}
}

func selectValues(src []byte, q *astjson.Query, mode string, stdout io.Writer, exitStatus bool, terminator byte) (int, error) {
	v, err := zon.Parse(src)
	if err != nil {
		return 0, err
	}
	results, err := q.Select(v)
	if err != nil {
		return 0, err
	}
	status := 0
	if exitStatus {
		if len(results) == 0 {
			return 4, nil
		}
		last, err := astjson.Unmarshal(results[len(results)-1])
		if err != nil {
			return 0, err
		}
		if last.Kind == zon.Null || (last.Kind == zon.Boolean && !last.Bool) {
			status = 1
		}
	}
	var out bytes.Buffer
	for _, result := range results {
		data, err := renderResult(mode, result)
		if err != nil {
			return 0, err
		}
		if terminator == 0 && bytes.IndexByte(data, 0) >= 0 {
			return 0, errors.New("rendered result contains a NUL byte with --null-output")
		}
		out.Write(data)
		out.WriteByte(terminator)
	}
	_, err = out.WriteTo(stdout)
	return status, err
}

func renderResult(mode string, data []byte) ([]byte, error) {
	if mode == "json" {
		return data, nil
	}
	v, err := astjson.Unmarshal(data)
	if err != nil {
		return nil, err
	}
	switch mode {
	case "raw":
		if v.Kind == zon.String {
			return []byte(v.Text), nil
		}
	case "plain":
		if v.Kind == zon.String || v.Kind == zon.Enum {
			return []byte(v.Text), nil
		}
	case "ident":
		if v.Kind != zon.String && v.Kind != zon.Enum {
			return nil, fmt.Errorf("cannot format %s as ZON identifier", v.Kind)
		}
		if !zon.ValidName(v.Text) {
			return nil, fmt.Errorf("cannot format %q as ZON identifier", v.Text)
		}
		return []byte(zon.FormatName(v.Text)), nil
	}
	return []byte(zon.Format(v)), nil
}
