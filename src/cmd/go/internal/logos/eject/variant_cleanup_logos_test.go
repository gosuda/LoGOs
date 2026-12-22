// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package eject

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func runCleanupVariant(mode, out string) {
	dir, _ := prepareVariantStateDir(out)
	writeVariantState(new(ejectPlan), dir)
	if mode == "cancel" {
		fmt.Println("ready")
		<-time.After(5 * time.Second)
		fmt.Fprintln(os.Stderr, "parent did not cancel helper")
		os.Exit(2)
	}
	if err := os.Truncate(filepath.Join(dir, "packages.json"), 0); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
}

func TestVariantExitCleanup(t *testing.T) {
	if mode := os.Getenv("LOGOS_TEST_VARIANT_CLEANUP"); mode != "" {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		if mode == "cancel" {
			r, w, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			os.Stdout = w
			go func() {
				var b [1]byte
				if _, err := r.Read(b[:]); err != nil {
					fmt.Fprintln(os.Stderr, "read variant readiness:", err)
					cancel()
					return
				}
				fmt.Fprintln(os.Stderr, "canceling live variant")
				cancel()
			}()
		}
		outs := spawnVariantEjects(ctx, []variantCtx{{goos: runtime.GOOS, goarch: runtime.GOARCH}}, filepath.Join(os.TempDir(), "staging"))
		absorbVariantState(new(ejectPlan), outs[0], outs[0], 0)
		t.Fatal("expected fatal variant error")
	}
	for _, tc := range []struct{ mode, diagnostic string }{
		{"cancel", "variant eject for GOOS="},
		{"absorb", "decode variant inventory"},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			root := t.TempDir()
			marker := filepath.Join(root, "logoseject-variant-neighbor")
			if err := os.WriteFile(marker, []byte("keep"), 0600); err != nil {
				t.Fatal(err)
			}
			exe, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.CommandContext(t.Context(), exe, "-test.run=^TestVariantExitCleanup$")
			cmd.Env = append(os.Environ(), "LOGOS_TEST_VARIANT_CLEANUP="+tc.mode, "TMPDIR="+root, "TMP="+root, "TEMP="+root)
			out, err := cmd.CombinedOutput()
			if err == nil || !strings.Contains(string(out), tc.diagnostic) || strings.Contains(string(out), "parent did not cancel helper") ||
				tc.mode == "cancel" && !strings.Contains(string(out), "canceling live variant") {
				t.Fatalf("wrong failure: %v\n%s", err, out)
			}
			entries, err := os.ReadDir(root)
			if err != nil || len(entries) != 1 {
				t.Errorf("scratch contents after exit: %v, %v", entries, err)
			}
			if got, err := os.ReadFile(marker); err != nil || string(got) != "keep" {
				t.Errorf("neighbor = %q, %v", got, err)
			}
		})
	}
}
