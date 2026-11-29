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

	"github.com/IvanIsCoding/zon2json-go/internal/edit"
)

func main() { os.Exit(run(os.Args[1:], os.Stderr)) }

func run(args []string, stderr io.Writer) int {
	f := flag.NewFlagSet("zon-edit", flag.ContinueOnError)
	f.SetOutput(stderr)
	file := f.String("file", "", "manifest to edit")
	f.Usage = func() {
		fmt.Fprintln(stderr, "Usage: zon-edit --file FILE {set PATH ZON | add PATH ZON | remove PATH [ZON]} [--then ...]")
	}
	if err := f.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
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
	// Serialize cooperating writers across the read/modify/rename transaction.
	lock := path + ".zon-edit.lock"
	l, err := os.OpenFile(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return fmt.Errorf("acquire edit lock: %w", err)
	}
	defer os.Remove(lock)
	if err := l.Close(); err != nil {
		return err
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("expected regular file")
	}
	src, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	out, err := edit.Apply(src, args)
	if err != nil || bytes.Equal(out, src) {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".zon-edit-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(out); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(info.Mode()); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
