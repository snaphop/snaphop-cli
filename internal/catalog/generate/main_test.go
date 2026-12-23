package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func TestRunWritesTheTable(t *testing.T) {
	t.Parallel()
	output := filepath.Join(t.TempDir(), "catalog_gen.go")
	var stderr bytes.Buffer
	if code := run(os.DirFS(".."), output, &stderr); code != 0 {
		t.Fatalf("run = %d: %s", code, stderr.String())
	}
	got, _ := os.ReadFile(output)
	want, _ := os.ReadFile(filepath.Join("..", "catalog_gen.go"))
	if string(got) != string(want) {
		t.Fatal("run wrote another table than the one committed")
	}
}

func TestRunSaysWhyItFails(t *testing.T) {
	t.Parallel()
	var stderr bytes.Buffer
	bad := fstest.MapFS{"maps.source.json": {Data: []byte("{")}}
	if code := run(bad, filepath.Join(t.TempDir(), "out.go"), &stderr); code != 1 || !strings.Contains(stderr.String(), "generate: maps.source.json") {
		t.Fatalf("run = %d: %s", code, stderr.String())
	}
	stderr.Reset()
	if code := run(fstest.MapFS{}, filepath.Join(t.TempDir(), "missing", "out.go"), &stderr); code != 1 {
		t.Fatalf("run into a missing directory = %d", code)
	}
}

// TestMain runs the real entry point, as go generate would, in a directory of copies.
func TestMainWritesTheTableHere(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	ended := exit
	defer func() { exit = ended }()
	code := -1
	exit = func(status int) { code = status }
	main()
	if data, err := os.ReadFile("catalog_gen.go"); code != 0 || err != nil || !strings.Contains(string(data), "var products = []Product{}") {
		t.Fatalf("main exited %d: %q, %v", code, data, err)
	}
}
