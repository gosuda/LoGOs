// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package syntax

import (
	"strings"
	"testing"
)

func posAtByte(src string, idx int) Pos {
	line, col := uint(1), uint(1)
	for i := range idx {
		if src[i] == '\n' {
			line++
			col = 1
		} else {
			col++
		}
	}
	return MakePos(NewFileBase("closeend.lgo"), line, col)
}

func lastIndexOf(t *testing.T, src, substr string) int {
	t.Helper()
	i := strings.Index(src, substr)
	if i < 0 {
		t.Fatalf("source %q lacks %q", src, substr)
	}
	return i + len(substr) - 1
}

func TestParenEndLogos(t *testing.T) {
	tests := []struct {
		name    string
		src     string
		open    string
		close   string
		bracket bool
		want    bool
	}{
		{"ordinary call outside string", "package p\nvar _ = f(g(1))\n", "f(", "1))", false, true},
		{"call inside interpolation", "package p\nvar _ = $\"x {f(y)} z\"\n", "f(", "y)", false, true},
		{"nested call string argument holds close paren", "package p\nvar _ = $\"x {f(g(\")\", 1))} z\"\n", "f(", "1))", false, true},
		{"nested interpolation outer call", "package p\nvar _ = $\"x {f($\"y {g(z)} w\")} q\"\n", "f(", "w\")", false, true},
		{"nested interpolation inner call", "package p\nvar _ = $\"x {f($\"y {g(z)} w\")} q\"\n", "g(", "z)", false, true},
		{"bracket index inside interpolation", "package p\nvar _ = $\"x {a[i]} z\"\n", "a[", "i]", true, true},
		{"rune and comment hold close paren", "package p\nvar _ = $\"x {f(')', y /* ) */)} z\"\n", "f(", "*/)", false, true},
		{"closure body as argument inside interpolation", "package p\nvar _ = $\"x {f(func() int { return 1 }())} z\"\n", "f(", "}())", false, true},
		{"no close before hole end", "package p\nvar _ = $\"x {f(y} z)\"\n", "f(", "", false, false},
		{"opener inside plain string", "package p\nvar _ = \"x f(y) z\"\n", "f(", "", false, false},
		{"call after multiline raw string in interpolation", "package p\nvar _ = $\"{fmt.Sprint(`prefix\n`, fmt.Errorf(\"wrap: %v\", err))}\"\n", "fmt.Errorf(", "err)", false, true},
		{"call after multiline raw string", "package p\nvar _ = f(`prefix\n`, g(1))\n", "g(", "1)", false, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			open := posAtByte(tc.src, lastIndexOf(t, tc.src, tc.open))
			var end Pos
			var ok bool
			if tc.bracket {
				end, ok = BracketEnd([]byte(tc.src), open, LogosMode)
			} else {
				end, ok = ParenEnd([]byte(tc.src), open, LogosMode)
			}
			if ok != tc.want {
				t.Fatalf("got ok=%v end=%v, want ok=%v", ok, end, tc.want)
			}
			if !tc.want {
				return
			}
			want := posAtByte(tc.src, lastIndexOf(t, tc.src, tc.close))
			if end.Line() != want.Line() || end.Col() != want.Col()+1 {
				t.Fatalf("got end %d:%d, want %d:%d", end.Line(), end.Col(), want.Line(), want.Col()+1)
			}
		})
	}
}
