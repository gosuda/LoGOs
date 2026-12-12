// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package logos

import (
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

func TestUnionNoTwoTierTag(t *testing.T) {
	src := "package main\ntype U interface {\nint | string\n}\nfunc f(x U) U { return switch x.(type) {\ncase int => 1\ncase string => 2\ncase nil => 0\n} }\n"
	out := lowerSnippetSrc(t, "notag.lgo", src)
	if strings.Count(out, "type U ") != 1 {
		t.Fatalf("lowered output must hold one U decl, got %d: %q", strings.Count(out, "type U "), out)
	}
	start := strings.Index(out, "type U interface")
	if start < 0 {
		t.Fatalf("lowered output missing union interface decl: %q", out)
	}
	rest := out[start:]
	before, _, found := strings.Cut(rest, "}")
	if !found {
		t.Fatalf("lowered output missing closing brace: %q", out)
	}
	decl := before + "}"
	if !strings.Contains(decl, "int | string") && !strings.Contains(decl, "int|string") {
		t.Fatalf("lowered output missing member set: %q", out)
	}
	if strings.Contains(decl, "Tag") || strings.Contains(decl, "struct") {
		t.Fatalf("lowered output uses two-tier tag layout: %q", out)
	}
}

// The synthesized default of an exhaustive terminating union switch must
// neither resolve to a user-declared panic nor break the source grammar:
// the call goes through the _logos_rt qualifier with an empty infinite
// loop behind it, and starts on its own statement boundary even when the
// last clause shares its line with the closing brace. The lowered text is
// therefore required to parse as Go.
func TestUnionTerminatingDefaultHygiene(t *testing.T) {
	shadowed := "package main\ntype A struct{}\ntype B struct{}\ntype U interface{ A | B }\nfunc Shadowed(panic int, u U) string {\n_ = panic\nswitch u.(type) {\ncase A:\nreturn \"a\"\ncase B:\nreturn \"b\"\ncase nil:\nreturn \"nil\"\n}\n}\n"
	out := lowerSnippetSrc(t, "shadowed.lgo", shadowed)
	if !strings.Contains(out, "_logos_rt.UnionNonMember") {
		t.Fatalf("lowered default calls an unqualified panic and can be captured:\n%s", out)
	}
	if !strings.Contains(out, "for {}") {
		t.Fatalf("lowered default lacks the terminating empty loop:\n%s", out)
	}
	mustParseGo(t, out)
	oneLine := "package main\ntype A struct{}\ntype B struct{}\ntype U interface{ A | B }\nfunc OneLine(u U) string {\nswitch u.(type) {\ncase A:\nreturn \"a\"\ncase B:\nreturn \"b\"\ncase nil:\nreturn \"nil\" }\n}\n"
	out = lowerSnippetSrc(t, "oneline.lgo", oneLine)
	if !strings.Contains(out, "default:") {
		t.Fatalf("lowered one-line switch lacks the default arm:\n%s", out)
	}
	mustParseGo(t, out)
}

func mustParseGo(t *testing.T, src string) {
	t.Helper()
	fset := token.NewFileSet()
	if _, err := parser.ParseFile(fset, "lowered.go", src, 0); err != nil {
		t.Fatalf("lowered output does not parse as Go: %v\n%s", err, src)
	}
}
