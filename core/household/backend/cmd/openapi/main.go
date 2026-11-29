// Command openapi writes the household backend's OpenAPI document to the
// path given as its only argument (`make openapi` passes api/openapi.yaml).
package main

import (
	"errors"
	"fmt"
	"os"

	"alfheim/household/internal/apispec"
)

var osExit = os.Exit

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		osExit(1)
	}
}

func run(args []string) error {
	if len(args) != 1 {
		return errors.New("usage: openapi <output file>")
	}
	out, err := apispec.Document().YAML()
	if err != nil {
		return err
	}
	return os.WriteFile(args[0], out, 0o644)
}
