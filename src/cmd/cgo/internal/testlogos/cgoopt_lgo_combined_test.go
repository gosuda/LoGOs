// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package testlogos

import (
	"internal/goexperiment"
	"internal/testenv"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestCgoOptLogosCombined exercises M20-S2..M20-S5 together in a mixed .lgo
// package (a Go-syntax cgo bridge file + a late contract file + a native .lgo
// caller passing a pointer-free typed field address and a heap-allocated struct
// pointer) under both GOEXPERIMENT=nologoscgoopt and GOEXPERIMENT=logoscgoopt.
func TestCgoOptLogosCombined(t *testing.T) {
	testenv.MustHaveGoBuild(t)
	testenv.MustHaveCGO(t)
	testenv.MustHaveExec(t)

	if !goexperiment.LogosCgoOpt {
		// Verify default-off contract in standard builds unless explicitly enabled.
		t.Log("GOEXPERIMENT=logoscgoopt is disabled in parent test binary (default-off preserved)")
	}

	dir := t.TempDir()
	mustWrite := func(rel, content string) {
		t.Helper()
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	mustWrite("go.mod", "module example.com/m20combined\n\ngo 1.27\n")
	mustWrite("logos.toml", "[build]\ncgo = \"restricted\"\ncgo_allowlist = [\"example.com/m20combined\"]\n")
	mustWrite("a_bridge.lgo", `package main

/*
#include <stdint.h>

typedef struct {
	int64_t a;
	int64_t b;
} pair_t;

static int64_t sum_pair(const int64_t *field_ptr, const pair_t *obj_ptr) {
	return *field_ptr + obj_ptr->a + obj_ptr->b;
}
*/
import "C"
import "unsafe"

type Pair struct {
	A int64
	B int64
}

func bridgeSum(fieldPtr *int64, objPtr *Pair) int64 {
	return int64(C.sum_pair((*C.int64_t)(unsafe.Pointer(fieldPtr)), (*C.pair_t)(unsafe.Pointer(objPtr))))
}
`)
	// Late contract input (M20-S3): supplies nocallback for sum_pair after a_bridge.lgo.
	mustWrite("z_contracts.lgo", `package main

/*
#cgo nocallback sum_pair
*/
import "C"
`)
	mustWrite("main.lgo", `package main

import "fmt"

type Holder struct {
	Scalar int64 = 12
	Tag    string = "ok"
}

func compute(extra int64?) int64 {
	h := &Holder{}
	p := &Pair{A: 10, B: 20}
	return bridgeSum(&h.Scalar, p) + (extra ?? 0)
}

func main() {
	var bonus int64? = 5
	fmt.Println(compute(bonus))
}
`)

	logosTool := filepath.Join(testenv.GOROOT(t), "bin", "logos")
	for _, exp := range []string{"nologoscgoopt", "logoscgoopt"} {
		t.Run(exp, func(t *testing.T) {
			cmd := testenv.Command(t, logosTool, "run", "-p=1", "-buildvcs=false", ".")
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=local", "CGO_ENABLED=1", "GOEXPERIMENT="+exp)
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("logos run (%s) failed: %v\n%s", exp, err, out)
			}
			if got := strings.TrimSpace(string(out)); got != "47" {
				t.Fatalf("logos run (%s) = %q, want 47", exp, got)
			}
		})
	}
}
