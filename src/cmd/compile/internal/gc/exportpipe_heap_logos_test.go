// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build unix && gc

package gc_test

import (
	"bytes"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestExportPipeHeapTypeParity(t *testing.T) {
	cases := []struct {
		name     string
		pkg      string
		main     string
		inline   string
		heapMove string
	}{
		{
			name: "NamedType",
			pkg: `package p

type Payload struct {
	V    int
	Next *Payload
}

func MakePayload(v int) any {
	x := Payload{V: v}
	x.Next = &x
	return &x
}

func Probe(v int) int { return v + 1 }
`,
			main: `package main

import "p"

var sink any

func main() {
	sink = p.MakePayload(41)
}
`,
			inline: "inlining call to p.MakePayload",
		},
		{
			name: "LocalType",
			pkg: `package p

func MakeLocal(v int) any {
	type local struct {
		V    int
		Next *local
	}
	x := local{V: v}
	x.Next = &x
	return &x
}

func Probe(v int) int { return v + 1 }
`,
			main: `package main

import "p"

var sink any

func main() {
	sink = p.MakeLocal(41)
}
`,
			inline: "inlining call to p.MakeLocal",
		},
		{
			name: "IndependentLocalType",
			pkg: `package p

func MakeIndependent(v int) any {
	type independent struct {
		P *int
		V int
	}
	n := v
	x := independent{P: &n, V: v}
	return &x
}

func Probe(v int) int { return v + 1 }
`,
			main: `package main

import "p"

var sink any

func main() {
	sink = p.MakeIndependent(41)
}
`,
			inline: "inlining call to p.MakeIndependent",
		},
		{
			name: "LocalInteriorFieldType",
			pkg: `package p

func MakeInteriorField(v int) *int {
	type interior struct {
		P *int
		V int
	}
	n := v
	interiorBox := interior{P: &n, V: v}
	return &interiorBox.V
}

func Probe(v int) int { return v + 1 }
`,
			main: `package main

import "p"

var sink *int

func main() {
	sink = p.MakeInteriorField(41)
}
`,
			inline:   "inlining call to p.MakeInteriorField",
			heapMove: "moved to heap: p.interiorBox",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			requireHeapTypeParity(t, tc.pkg, tc.main, tc.inline, tc.heapMove)
		})
	}
}

func requireHeapTypeParity(t *testing.T, pkgSrc, mainSrc, inlineCall, heapMove string) {
	t.Helper()
	ctx, cmd := exportPipeProducer(t)
	if err := os.WriteFile("p.go", []byte(pkgSrc), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("main.go", []byte(mainSrc), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir("serial", 0700); err != nil {
		t.Fatal(err)
	}
	// Serial reference in the same symbol-index mode, without -exportpipe.
	serial := exportCompiler(ctx, t, "-p", "p", "-o", "serial/p.a", "-linkobj", "serial/p.o", "-earlysymidx", "p.go")
	if out, err := serial.CombinedOutput(); err != nil {
		t.Fatalf("serial producer: %v\n%s", err, out)
	}
	want := compileImporter(ctx, t, "serial")
	if !bytes.Contains(want, []byte(inlineCall)) {
		t.Fatalf("serial importer diagnostics missing %q:\n%s", inlineCall, want)
	}
	if heapMove != "" && !bytes.Contains(want, []byte(heapMove)) {
		t.Fatalf("serial importer diagnostics missing %q:\n%s", heapMove, want)
	}

	log := startWithSSAGate(ctx, t, cmd)
	requireAbsent(t, "p.o")
	requirePKGDEFParity(t, "p.a", "serial/p.a")
	requireSerialFile(t, "p.a")
	got := compileImporter(ctx, t, ".")
	if !bytes.Contains(got, []byte(inlineCall)) {
		t.Fatalf("early importer diagnostics missing %q:\n%s", inlineCall, got)
	}
	if heapMove != "" && !bytes.Contains(got, []byte(heapMove)) {
		t.Fatalf("early importer diagnostics missing %q:\n%s", heapMove, got)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("importer diagnostics differ: early:\n%s\nserial:\n%s", got, want)
	}
	requireSerialFile(t, "main.a")

	drainSSA(ctx, t)
	if err := cmd.Wait(); err != nil {
		t.Fatalf("producer: %v\n%s", err, log)
	}
	requirePKGDEFParity(t, "p.a", "serial/p.a")
	requireSerialFile(t, "p.a")
	requireSerialFile(t, "p.o")
}

func requirePKGDEFParity(t *testing.T, earlyName, serialName string) {
	t.Helper()
	earlyData, err := os.ReadFile(earlyName)
	if err != nil {
		t.Fatal(err)
	}
	serialData, err := os.ReadFile(serialName)
	if err != nil {
		t.Fatal(err)
	}
	earlyPkg, err := pkgdefMember(earlyData)
	if err != nil {
		t.Fatalf("early %s: %v", earlyName, err)
	}
	serialPkg, err := pkgdefMember(serialData)
	if err != nil {
		t.Fatalf("serial %s: %v", serialName, err)
	}
	if !bytes.Equal(earlyPkg, serialPkg) {
		at := 0
		for at < len(earlyPkg) && at < len(serialPkg) && earlyPkg[at] == serialPkg[at] {
			at++
		}
		t.Fatalf("__.PKGDEF differs from serial build (early %d bytes, serial %d bytes, first difference at byte %d)", len(earlyPkg), len(serialPkg), at)
	}
}

func pkgdefMember(data []byte) ([]byte, error) {
	const header = "!<arch>\n"
	if len(data) < len(header) || string(data[:len(header)]) != header {
		return nil, fmt.Errorf("missing archive header")
	}
	for off := len(header); off+60 <= len(data); {
		hdr := data[off : off+60]
		if string(hdr[58:60]) != "`\n" {
			return nil, fmt.Errorf("invalid archive header at %d", off)
		}
		name := strings.TrimSuffix(strings.TrimSpace(string(hdr[:16])), "/")
		size, err := strconv.ParseInt(strings.TrimSpace(string(hdr[48:58])), 10, 64)
		if err != nil {
			return nil, fmt.Errorf("archive member %q size: %w", name, err)
		}
		start := off + 60
		end := start + int(size)
		if end < start || end > len(data) {
			return nil, fmt.Errorf("archive member %q truncated", name)
		}
		if name == "__.PKGDEF" {
			return data[start:end], nil
		}
		off = end
		if size%2 == 1 {
			off++
		}
	}
	return nil, fmt.Errorf("missing __.PKGDEF member")
}
