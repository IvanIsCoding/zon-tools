// Command zon-edit edits a ZON manifest in place.
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/IvanIsCoding/zon-tools/zonlib/edit"
)

const version = "0.0.3"

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, stdout, stderr io.Writer) int {
	f := flag.NewFlagSet("zon-edit", flag.ContinueOnError)
	f.SetOutput(stderr)
	showVersion := f.Bool("version", false, "print version and exit")
	file := f.String("file", "", "manifest to edit")
	f.Usage = func() {
		fmt.Fprintln(stderr, "Usage: zon-edit --version\n       zon-edit --file FILE {set PATH ZON | add PATH ZON | remove PATH [ZON]} [--then ...]")
	}
	if err := f.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *showVersion {
		fmt.Fprintln(stdout, f.Name(), version)
		return 0
	}
	if *file == "" {
		fmt.Fprintln(stderr, "zon-edit: --file requires a manifest path")
		f.Usage()
		return 2
	}
	if err := editFile(*file, f.Args()); err != nil {
		fmt.Fprintf(stderr, "zon-edit: %s: %v\n", *file, err)
		return 1
	}
	return 0
}

func editFile(path string, args []string) error {
	path, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("expected regular file")
	}
	src, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	out, err := edit.Apply(src, args)
	if err != nil || bytes.Equal(out, src) {
		return err
	}
	return os.WriteFile(path, out, info.Mode().Perm())
}
