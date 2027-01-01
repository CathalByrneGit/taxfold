//go:build js

// Command taxfold-demo is taxfold's web API compiled to WebAssembly for the
// browser demo. It runs in a Web Worker: the page sends it requests and it
// answers them from an invented person's records, held in memory. It is built
// only with GOOS=js and is never part of the normal binary.
package main

import (
	"fmt"
	"os"

	"github.com/CathalByrneGit/taxfold/internal/demo"
)

func main() {
	if err := run(); err != nil {
		post(map[string]any{"type": "failed", "message": err.Error()})
		return
	}
	post(map[string]any{"type": "ready"})
	select {} // answer requests until the worker is stopped
}

func run() error {
	// Go keeps larger uploads in /tmp; the profile is the invented person's.
	for _, d := range []string{"/tmp", "/profile"} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return fmt.Errorf("demo: %w", err)
		}
	}
	h, err := demo.New("/profile")
	if err != nil {
		return err
	}
	install(h)
	return nil
}
