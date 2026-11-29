package main

import (
	"io"
	"os"

	"github.com/IvanIsCoding/zon2json-go/internal/convert"
	zon "github.com/IvanIsCoding/zon2json-go/zonlib"
	"github.com/IvanIsCoding/zon2json-go/zonlib/astjson"
)

func main() { os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)) }

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	return convert.Run("astjson2zon", transform, args, stdin, stdout, stderr)
}

func transform(src []byte) ([]byte, error) {
	v, err := astjson.Unmarshal(src)
	if err != nil {
		return nil, err
	}
	out := []byte(zon.Format(v))
	if _, err := zon.Parse(out); err != nil {
		return nil, err
	}
	return out, nil
}
