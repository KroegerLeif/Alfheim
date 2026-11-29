package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRunWritesSpec(t *testing.T) {
	path := filepath.Join(t.TempDir(), "openapi.yaml")
	if err := run([]string{path}); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(path); err != nil || info.Size() == 0 {
		t.Fatalf("spec not written: %v", err)
	}
}

func TestMainExitsOnBadUsage(t *testing.T) {
	code := 0
	osExit = func(c int) { code = c }
	t.Cleanup(func() { osExit = os.Exit })
	os.Args = []string{"openapi"}
	main()
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
}
