// Package testcorpus runs tests against the shared ZON fixture files.
package testcorpus

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func Run(t *testing.T, root string, check func(t *testing.T, src []byte, valid bool)) {
	t.Helper()
	for _, group := range []string{"valid", "invalid"} {
		groupDir := filepath.Join(root, group)
		count := 0
		err := fs.WalkDir(os.DirFS(groupDir), ".", func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() || filepath.Ext(path) != ".zon" {
				return nil
			}
			count++
			t.Run(group+"/"+path, func(t *testing.T) {
				src, err := os.ReadFile(filepath.Join(groupDir, path))
				if err != nil {
					t.Fatal(err)
				}
				check(t, src, group == "valid")
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if count == 0 {
			t.Fatalf("no fixtures in %s", groupDir)
		}
	}
}
