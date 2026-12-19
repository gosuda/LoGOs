// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package work

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"cmd/go/internal/cfg"
)

func buildTestArchive(members [][2]string) []byte {
	var buf bytes.Buffer
	buf.WriteString(arMagic)
	for _, m := range members {
		name, body := m[0], m[1]
		fmt.Fprintf(&buf, "%-16s%-12d%-6d%-6d%-8o%-10d`\n", name, 0, 0, 0, 0o644, len(body))
		buf.WriteString(body)
		if len(body)%2 != 0 {
			buf.WriteByte('\n')
		}
	}
	return buf.Bytes()
}

func TestReadArchiveExportID(t *testing.T) {
	oldToolchain := cfg.BuildToolchainName
	cfg.BuildToolchainName = "gc"
	t.Cleanup(func() { cfg.BuildToolchainName = oldToolchain })

	dir := t.TempDir()

	// Two archives with identical __.PKGDEF but different object payloads must
	// produce the exact same export ID.
	a1 := filepath.Join(dir, "a1.a")
	a2 := filepath.Join(dir, "a2.a")
	if err := os.WriteFile(a1, buildTestArchive([][2]string{
		{"__.PKGDEF", "go object darwin arm64 export-v1\n"},
		{"_go_.o", "private implementation v1"},
	}), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(a2, buildTestArchive([][2]string{
		{"__.PKGDEF", "go object darwin arm64 export-v1\n"},
		{"_go_.o", "private implementation v2 with different length"},
	}), 0o666); err != nil {
		t.Fatal(err)
	}

	id1, ok1 := readArchiveExportID(a1)
	id2, ok2 := readArchiveExportID(a2)
	if !ok1 || !ok2 {
		t.Fatalf("readArchiveExportID failed: ok1=%v ok2=%v", ok1, ok2)
	}
	if id1 != id2 {
		t.Fatalf("export IDs differ for identical __.PKGDEF: %q vs %q", id1, id2)
	}

	// Changing __.PKGDEF must change the export ID.
	a3 := filepath.Join(dir, "a3.a")
	if err := os.WriteFile(a3, buildTestArchive([][2]string{
		{"__.PKGDEF", "go object darwin arm64 export-v2\n"},
		{"_go_.o", "private implementation v1"},
	}), 0o666); err != nil {
		t.Fatal(err)
	}
	id3, ok3 := readArchiveExportID(a3)
	if !ok3 || id3 == id1 {
		t.Fatalf("expected different export ID after __.PKGDEF change: id3=%q ok3=%v", id3, ok3)
	}

	// Missing __.PKGDEF, non-ar file, and truncated member must return false.
	noPkgdef := filepath.Join(dir, "nopkgdef.a")
	if err := os.WriteFile(noPkgdef, buildTestArchive([][2]string{
		{"_go_.o", "object only"},
	}), 0o666); err != nil {
		t.Fatal(err)
	}
	if _, ok := readArchiveExportID(noPkgdef); ok {
		t.Fatalf("expected false when __.PKGDEF is missing")
	}

	badAr := filepath.Join(dir, "bad.a")
	if err := os.WriteFile(badAr, []byte("not an archive"), 0o666); err != nil {
		t.Fatal(err)
	}
	if _, ok := readArchiveExportID(badAr); ok {
		t.Fatalf("expected false for non-archive file")
	}

	trunc := filepath.Join(dir, "trunc.a")
	data := buildTestArchive([][2]string{{"__.PKGDEF", "0123456789abcdef"}})
	if err := os.WriteFile(trunc, data[:len(data)-4], 0o666); err != nil {
		t.Fatal(err)
	}
	if _, ok := readArchiveExportID(trunc); ok {
		t.Fatalf("expected false for truncated __.PKGDEF")
	}

	// compileInputID uses export ID for gc when available, else falls back to contentID.
	act := &Action{buildID: "act1/obj1", exportID: id1}
	if got := act.compileInputID(); got != "export:"+id1 {
		t.Fatalf("compileInputID() = %q, want %q", got, "export:"+id1)
	}
	actNoExport := &Action{buildID: "act1/obj1"}
	if got := actNoExport.compileInputID(); got != "obj1" {
		t.Fatalf("compileInputID() fallback = %q, want %q", got, "obj1")
	}
	cfg.BuildToolchainName = "gccgo"
	if got := act.compileInputID(); got != "obj1" {
		t.Fatalf("compileInputID() gccgo = %q, want %q", got, "obj1")
	}
}
func TestReadArchiveExportIDIgnoresHeaderBuildID(t *testing.T) {
	oldToolchain := cfg.BuildToolchainName
	cfg.BuildToolchainName = "gc"
	t.Cleanup(func() { cfg.BuildToolchainName = oldToolchain })

	dir := t.TempDir()
	a1 := filepath.Join(dir, "h1.a")
	a2 := filepath.Join(dir, "h2.a")
	if err := os.WriteFile(a1, buildTestArchive([][2]string{
		{"__.PKGDEF", "go object windows amd64 go1.27\nbuild id \"aaa/111\"\n\n$$B\nexport-bytes\n"},
		{"_go_.o", "obj-v1"},
	}), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(a2, buildTestArchive([][2]string{
		{"__.PKGDEF", "go object windows amd64 go1.27\nbuild id \"bbb/222\"\n\n$$B\nexport-bytes\n"},
		{"_go_.o", "obj-v2"},
	}), 0o666); err != nil {
		t.Fatal(err)
	}
	id1, ok1 := readArchiveExportID(a1)
	id2, ok2 := readArchiveExportID(a2)
	if !ok1 || !ok2 {
		t.Fatalf("readArchiveExportID failed: ok1=%v ok2=%v", ok1, ok2)
	}
	if id1 != id2 {
		t.Fatalf("export IDs differed only by header build id: %q vs %q", id1, id2)
	}
}

func TestReadArchiveExportIDIncludesLogosMember(t *testing.T) {
	oldToolchain := cfg.BuildToolchainName
	cfg.BuildToolchainName = "gc"
	t.Cleanup(func() { cfg.BuildToolchainName = oldToolchain })

	dir := t.TempDir()
	a1 := filepath.Join(dir, "logos1.a")
	a2 := filepath.Join(dir, "logos2.a")
	a3 := filepath.Join(dir, "logos3.a")
	pkgdef := "go object windows amd64 go1.27\nbuild id \"aaa/111\"\n\n$$B\nexport-bytes\n"
	if err := os.WriteFile(a1, buildTestArchive([][2]string{
		{"__.PKGDEF", pkgdef},
		{"_go_.o", "obj-v1"},
		{"__.LOGOS", "comptime template v1"},
	}), 0o666); err != nil {
		t.Fatal(err)
	}
	// Changing only _go_.o must preserve the export ID.
	if err := os.WriteFile(a2, buildTestArchive([][2]string{
		{"__.PKGDEF", pkgdef},
		{"_go_.o", "obj-v2-different-length"},
		{"__.LOGOS", "comptime template v1"},
	}), 0o666); err != nil {
		t.Fatal(err)
	}
	// Changing __.LOGOS with identical __.PKGDEF must change the export ID.
	if err := os.WriteFile(a3, buildTestArchive([][2]string{
		{"__.PKGDEF", pkgdef},
		{"_go_.o", "obj-v1"},
		{"__.LOGOS", "comptime template v2"},
	}), 0o666); err != nil {
		t.Fatal(err)
	}

	id1, ok1 := readArchiveExportID(a1)
	id2, ok2 := readArchiveExportID(a2)
	id3, ok3 := readArchiveExportID(a3)
	if !ok1 || !ok2 || !ok3 {
		t.Fatalf("readArchiveExportID failed: ok1=%v ok2=%v ok3=%v", ok1, ok2, ok3)
	}
	if id1 != id2 {
		t.Fatalf("export IDs differed when only _go_.o changed: %q vs %q", id1, id2)
	}
	if id1 == id3 {
		t.Fatalf("expected different export ID after __.LOGOS changed: %q", id1)
	}
}

func TestReadArchiveExportIDOversizedHeader(t *testing.T) {
	oldToolchain := cfg.BuildToolchainName
	cfg.BuildToolchainName = "gc"
	t.Cleanup(func() { cfg.BuildToolchainName = oldToolchain })

	var buf bytes.Buffer
	buf.WriteString(arMagic)
	fmt.Fprintf(&buf, "%-16s%-12d%-6d%-6d%-8o%-10d`\n", "__.PKGDEF", 0, 0, 0, 0o644, int64(9999999999))
	buf.WriteString("tiny")

	p := filepath.Join(t.TempDir(), "oversized.a")
	if err := os.WriteFile(p, buf.Bytes(), 0o666); err != nil {
		t.Fatal(err)
	}
	if _, ok := readArchiveExportID(p); ok {
		t.Fatalf("expected false for oversized __.PKGDEF header")
	}
}
