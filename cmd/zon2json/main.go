package main

import (
	"io"
	"os"

	"github.com/IvanIsCoding/zon-tools/internal/convert"
	zon "github.com/IvanIsCoding/zon-tools/zonlib"
	"github.com/IvanIsCoding/zon-tools/zonlib/astjson"
)

func main() { os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)) }

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	return convert.Run("zon2json", transform, args, stdin, stdout, stderr)
}

func transform(src []byte) ([]byte, error) {
	v, err := zon.Parse(src)
	if err != nil {
		return nil, err
	}
	return astjson.Marshal(v)
}
