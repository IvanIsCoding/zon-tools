//go:build mage

package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/magefile/mage/mg"
	"golang.org/x/tools/cover"
)

const modulePrefix = "github.com/IvanIsCoding/zon-tools/"

func run(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}

// Build compiles the library and commands.
func Build() error { return run("go", "build", "./...") }

// Test runs the Go suite.
func Test() error { return run("go", "test", "./...") }

// Vet checks the Go sources.
func Vet() error { return run("go", "vet", "./...") }

// Generate rebuilds the parser via `go generate ./zonlib` (set PEG to override `peg` on PATH).
func Generate() error {
	return run("go", "generate", "./zonlib")
}

// Oracle builds the pinned Zig Wasm guest and compares it with the Go parser.
func Oracle() error {
	return run("go", "-C", "internal/oracle", "test", "-count=1", "./...")
}

// Cover groups code coverage targets.
type Cover mg.Namespace

// Table runs tests and prints per-file statement coverage (excluding generated and test-helper files).
func (Cover) Table() error {
	return runCover("")
}

// File runs tests, writes the filtered coverprofile to outPath, and prints per-file coverage.
func (Cover) File(outPath string) error {
	return runCover(outPath)
}

func excludeFromCoverage(fileName string) bool {
	rel := strings.TrimPrefix(fileName, modulePrefix)
	return strings.HasSuffix(rel, "_generated.go") || strings.HasPrefix(rel, "internal/testcorpus/")
}

func runCover(outPath string) error {
	tmp, err := os.CreateTemp("", "zon-tools-cover-*.out")
	if err != nil {
		return err
	}
	rawPath := tmp.Name()
	if err := tmp.Close(); err != nil {
		os.Remove(rawPath)
		return err
	}
	defer os.Remove(rawPath)

	if err := run("go", "test", "-coverpkg=./...", "-coverprofile="+rawPath, "./..."); err != nil {
		return err
	}

	profiles, err := cover.ParseProfiles(rawPath)
	if err != nil {
		return err
	}
	profiles = slices.DeleteFunc(profiles, func(p *cover.Profile) bool {
		return excludeFromCoverage(p.FileName)
	})

	if outPath != "" {
		if err := writeProfiles(outPath, profiles); err != nil {
			return err
		}
	}
	return printCoverageTable(profiles)
}

func writeProfiles(path string, profiles []*cover.Profile) error {
	var buf bytes.Buffer
	mode := "set"
	if len(profiles) > 0 && profiles[0].Mode != "" {
		mode = profiles[0].Mode
	}
	fmt.Fprintf(&buf, "mode: %s\n", mode)
	for _, p := range profiles {
		for _, b := range p.Blocks {
			fmt.Fprintf(&buf, "%s:%d.%d,%d.%d %d %d\n",
				p.FileName, b.StartLine, b.StartCol, b.EndLine, b.EndCol, b.NumStmt, b.Count)
		}
	}
	return os.WriteFile(path, buf.Bytes(), 0644)
}

func printCoverageTable(profiles []*cover.Profile) error {
	fmt.Println()
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "FILE\tCOVERED\tTOTAL\tCOVERAGE")

	var grandCovered, grandTotal int
	for _, p := range profiles {
		var covered, total int
		for _, b := range p.Blocks {
			total += b.NumStmt
			if b.Count > 0 {
				covered += b.NumStmt
			}
		}
		grandCovered += covered
		grandTotal += total
		name := strings.TrimPrefix(p.FileName, modulePrefix)
		fmt.Fprintf(w, "%s\t%d\t%d\t%s\n", name, covered, total, formatPercent(covered, total))
	}
	fmt.Fprintf(w, "TOTAL\t%d\t%d\t%s\n", grandCovered, grandTotal, formatPercent(grandCovered, grandTotal))
	return w.Flush()
}

func formatPercent(covered, total int) string {
	if total == 0 {
		return "0.0%"
	}
	return fmt.Sprintf("%.1f%%", float64(covered)*100/float64(total))
}
