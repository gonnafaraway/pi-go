//go:build ignore

// Run with go generate from the tui package.
package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func main() {
	root, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/alecthomas/chroma/v2").Output()
	if err != nil {
		panic(err)
	}
	dir := strings.TrimSpace(string(root))
	source := filepath.Join(dir, "lexers", "embedded")
	entries, err := os.ReadDir(source)
	if err != nil {
		panic(err)
	}
	var data bytes.Buffer
	archive := zip.NewWriter(&data)
	for _, file := range entries {
		if file.IsDir() || filepath.Ext(file.Name()) != ".xml" {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(source, file.Name()))
		if err != nil {
			panic(err)
		}
		w, err := archive.Create(file.Name())
		if err != nil {
			panic(err)
		}
		if _, err = w.Write(raw); err != nil {
			panic(err)
		}
	}
	if err = archive.Close(); err != nil {
		panic(err)
	}
	license, err := os.ReadFile(filepath.Join(dir, "COPYING"))
	if err != nil {
		panic(err)
	}
	if err = os.WriteFile("grammar/COPYING", license, 0o644); err != nil {
		panic(err)
	}
	if err = os.WriteFile("grammar/lexers.zip", data.Bytes(), 0o644); err != nil {
		panic(err)
	}
	fmt.Println("Wrote Chroma grammar archive", data.Len(), "bytes")
}
