// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main

import (
	"bytes"
	"go/format"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestEdit(t *testing.T) {
	src := []byte(`flag.Bool("s", false, "simplify code")`)
	for _, bad := range [][]byte{nil, bytes.Repeat(src, 2)} {
		if _, err := edit(bad); err == nil {
			t.Fatalf("accepted ambiguous input %q", bad)
		}
	}
	got, err := edit(src)
	if err != nil || string(got) != `flag.Bool("s", true, "simplify code")` {
		t.Fatalf("edit = %q, %v", got, err)
	}
}

func TestAllocatedBytes(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, "a")
	if err := os.WriteFile(name, []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(name, filepath.Join(dir, "b")); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(name)
	if err != nil {
		t.Fatal(err)
	}
	want := info.Sys().(*syscall.Stat_t).Blocks * 512
	if got, err := allocatedBytes(dir); err != nil || got != want {
		t.Fatalf("allocatedBytes = %d, %v, want %d", got, err, want)
	}
}

func TestPairedOrder(t *testing.T) {
	if got := order(0); got != [2]int{0, 1} {
		t.Fatalf("first pair %v", got)
	}
	if got := order(1); got != [2]int{1, 0} {
		t.Fatalf("second pair %v", got)
	}
}

func TestFixture(t *testing.T) {
	input, normal, simplified := fixture()
	formatted, err := format.Source(input)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(formatted, normal) || bytes.Equal(normal, simplified) {
		t.Fatal("fixture must distinguish normal and simplified output")
	}
}
