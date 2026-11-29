package main

import (
	"io"
	"os"

	"github.com/IvanIsCoding/zon-tools/internal/convert"
	"github.com/IvanIsCoding/zon-tools/zonlib/astjson"
)

func main() { os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)) }

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	return convert.Run("astjson2zon", astjson.Render, args, stdin, stdout, stderr)
}
