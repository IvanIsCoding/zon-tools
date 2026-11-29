package convert

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
)

func Run(name string, convert func([]byte) ([]byte, error), args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { fmt.Fprintf(stderr, "Usage: %s [FILE|-]\n", name) }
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
		fmt.Fprintln(stderr, name+":", err)
		return 1
	}
	out, err := convert(src)
	if err != nil {
		fmt.Fprintf(stderr, "%s: %s: %v\n", name, path, err)
		return 1
	}
	if _, err := stdout.Write(append(out, '\n')); err != nil {
		fmt.Fprintln(stderr, name+":", err)
		return 1
	}
	return 0
}
