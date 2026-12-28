// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package logos

import (
	"errors"
	"testing"
)

func TestWasmJSRunnerFallbackToBun(t *testing.T) {
	// Node preferred when both exist.
	got, ok := wasmJSRunnerLookPath(func(bin string) (string, error) {
		switch bin {
		case "node":
			return "/usr/bin/node", nil
		case "bun":
			return "/usr/bin/bun", nil
		default:
			return "", errors.New("not found")
		}
	})
	if !ok || got != "/usr/bin/node" {
		t.Fatalf("got (%q, %v), want (/usr/bin/node, true)", got, ok)
	}

	// Falls back to bun when node is absent.
	got, ok = wasmJSRunnerLookPath(func(bin string) (string, error) {
		if bin == "bun" {
			return "/opt/bun/bin/bun", nil
		}
		return "", errors.New("not found")
	})
	if !ok || got != "/opt/bun/bin/bun" {
		t.Fatalf("got (%q, %v), want (/opt/bun/bin/bun, true)", got, ok)
	}

	// Reports false when neither is available.
	if got, ok := wasmJSRunnerLookPath(func(string) (string, error) { return "", errors.New("missing") }); ok || got != "" {
		t.Fatalf("got (%q, %v), want (\"\", false)", got, ok)
	}
}
