// Command generate writes the command table, catalog_gen.go, from the products' copied tool files in
// the current directory. `go generate ./internal/catalog` runs it there.
package main

import (
	"fmt"
	"io"
	"io/fs"
	"os"

	"github.com/snaphop/snaphop-cli/internal/atomicfile"
	"github.com/snaphop/snaphop-cli/internal/catalog"
)

// exit ends the process; tests replace it.
var exit = os.Exit

func main() { exit(run(os.DirFS("."), catalog.GeneratedFile, os.Stderr)) }

// run writes the table to output from the files in dir, and says why when it cannot.
func run(dir fs.FS, output string, stderr io.Writer) int {
	table, err := catalog.Generate(dir)
	if err == nil {
		err = atomicfile.Write(output, table, 0o644)
	}
	if err != nil {
		fmt.Fprintln(stderr, "generate:", err)
		return 1
	}
	return 0
}
