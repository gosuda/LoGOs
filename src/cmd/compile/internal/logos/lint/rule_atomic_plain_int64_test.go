// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lint

import (
	"cmp"
	"internal/testenv"
	"slices"
	"strings"
	"testing"

	"cmd/compile/internal/syntax"
	"cmd/compile/internal/types2"
)

func applyAtomicFix(t *testing.T, src string, pos, end syntax.Pos, f Fix) string {
	t.Helper()
	type edit struct {
		start, stop int
		text        string
	}
	raw := []byte(src)
	p0, ok1 := sourceOffset(raw, pos)
	p1, ok2 := sourceOffset(raw, end)
	if !ok1 || !ok2 {
		t.Fatalf("bad primary span %v..%v", pos, end)
	}
	edits := []edit{{start: p0, stop: p1, text: f.Replacement}}
	for _, ce := range f.CompanionEdits() {
		c0, ok1 := sourceOffset(raw, ce.Pos)
		c1, ok2 := sourceOffset(raw, ce.End)
		if !ok1 || !ok2 {
			t.Fatalf("bad companion span %v..%v", ce.Pos, ce.End)
		}
		edits = append(edits, edit{start: c0, stop: c1, text: ce.Replacement})
	}
	slices.SortFunc(edits, func(a, b edit) int {
		return cmp.Compare(b.start, a.start)
	})
	out := slices.Clone(raw)
	for _, e := range edits {
		tail := slices.Clone(out[e.stop:])
		out = append(out[:e.start], []byte(e.text)...)
		out = append(out, tail...)
	}
	return string(out)
}

func TestAtomicPlainInt64CompanionEdits(t *testing.T) {
	testenv.MustHaveGoBuild(t)

	tests := []struct {
		name string
		kind Kind
		file string
		src  string
		want string
	}{
		{
			name: "all int64 ops and nested call",
			kind: KindGo,
			file: "x.go",
			src: `package p

import "sync/atomic"

var count int64

func delta() int64 { return 2 }

func exercise() int64 {
	atomic.StoreInt64(&count, atomic.LoadInt64(&count)+delta())
	_ = atomic.AddInt64(&count, delta())
	_ = atomic.SwapInt64(&count, 3)
	_ = atomic.CompareAndSwapInt64(&count, (1 + 2), delta())
	_ = atomic.AndInt64(&count, 0xff)
	_ = atomic.OrInt64(&count, 0x10)
	return atomic.LoadInt64((&count))
}
`,
			want: `package p

import "sync/atomic"

var count atomic.Int64

func delta() int64 { return 2 }

func exercise() int64 {
	count.Store(count.Load()+delta())
	_ = count.Add(delta())
	_ = count.Swap(3)
	_ = count.CompareAndSwap((1 + 2), delta())
	_ = count.And(0xff)
	_ = count.Or(0x10)
	return count.Load()
}
`,
		},
		{
			name: "uint64 unexported struct field in lgo",
			kind: KindLgo,
			file: "x.lgo",
			src: `package p

import "sync/atomic"

type stats struct {
	hits uint64
	name string
}

func bump(s *stats) uint64 {
	atomic.StoreUint64(&s.hits, 1)
	_ = atomic.CompareAndSwapUint64(&s.hits, 1, 2)
	_ = atomic.AndUint64(&s.hits, 7)
	_ = atomic.OrUint64(&s.hits, 8)
	_ = atomic.SwapUint64(&s.hits, 9)
	_ = atomic.AddUint64(&(*s).hits, 1)
	return atomic.LoadUint64(&s.hits)
}

func makeStats() *stats {
	return &stats{name: "ok"}
}
`,
			want: `package p

import "sync/atomic"

type stats struct {
	hits atomic.Uint64
	name string
}

func bump(s *stats) uint64 {
	s.hits.Store(1)
	_ = s.hits.CompareAndSwap(1, 2)
	_ = s.hits.And(7)
	_ = s.hits.Or(8)
	_ = s.hits.Swap(9)
	_ = (*s).hits.Add(1)
	return s.hits.Load()
}

func makeStats() *stats {
	return &stats{name: "ok"}
}
`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := checkSrc(t, tt.kind, tt.file, tt.src)
			var got *Result
			results := Run(in)
			for i := range results {
				if results[i].Rule == "portability::atomic_plain_int64" {
					got = &results[i]
					break
				}
			}
			if got == nil || len(got.Fixes) != 1 || len(got.Fixes[0].CompanionEdits()) == 0 {
				t.Fatalf("expected multi-span atomic autofix, got %+v", results)
			}
			rewritten := applyAtomicFix(t, tt.src, got.Pos, got.End, got.Fixes[0])
			if rewritten != tt.want {
				t.Fatalf("rewritten:\n%s\nwant:\n%s", rewritten, tt.want)
			}
			// Verify rewritten source typechecks cleanly with zero remaining atomic_plain_int64 findings.
			rechecked := Run(checkSrc(t, tt.kind, tt.file, rewritten))
			for _, r := range rechecked {
				if r.Rule == "portability::atomic_plain_int64" {
					t.Fatalf("rewritten source still triggered atomic_plain_int64: %+v", r)
				}
			}
		})
	}
}

func TestAtomicPlainInt64OmitsCompanionEditsWhenUnsafe(t *testing.T) {
	testenv.MustHaveGoBuild(t)

	cases := []struct {
		name string
		kind Kind
		src  string
	}{
		{
			name: "exported variable",
			kind: KindGo,
			src: `package p
import "sync/atomic"
var Plain int64
func f() int64 { return atomic.LoadInt64(&Plain) }
`,
		},
		{
			name: "variable with initializer",
			kind: KindGo,
			src: `package p
import "sync/atomic"
var plain int64 = 1
func f() int64 { return atomic.LoadInt64(&plain) }
`,
		},
		{
			name: "shared multi-var declaration",
			kind: KindGo,
			src: `package p
import "sync/atomic"
var plain, sibling int64
func f() int64 { return atomic.LoadInt64(&plain) + sibling }
`,
		},
		{
			name: "mixed plain read and atomic load",
			kind: KindGo,
			src: `package p
import "sync/atomic"
var plain int64
func f() int64 { _ = plain; return atomic.LoadInt64(&plain) }
`,
		},
		{
			name: "aliased sync/atomic import",
			kind: KindGo,
			src: `package p
import sa "sync/atomic"
var plain int64
func f() int64 { return sa.LoadInt64(&plain) }
`,
		},
		{
			name: "positional struct literal",
			kind: KindGo,
			src: `package p
import "sync/atomic"
type box struct { v int64 }
func f() int64 { b := box{0}; return atomic.LoadInt64(&b.v) }
`,
		},
		{
			name: "shared struct field type",
			kind: KindGo,
			src: `package p
import "sync/atomic"
type box struct { a, b int64 }
func f(x *box) int64 { return atomic.LoadInt64(&x.a) }
`,
		},
		{
			name: "struct field with default in lgo",
			kind: KindLgo,
			src: `package p
import "sync/atomic"
type box struct { v int64 = 1 }
func f(x *box) int64 { return atomic.LoadInt64(&x.v) }
`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ext := ".go"
			if tc.kind == KindLgo {
				ext = ".lgo"
			}
			in := checkSrc(t, tc.kind, "x"+ext, tc.src)
			var found *Fix
			for _, r := range Run(in) {
				if r.Rule == "portability::atomic_plain_int64" && len(r.Fixes) == 1 {
					found = &r.Fixes[0]
				}
			}
			if found == nil {
				t.Fatalf("expected atomic_plain_int64 diagnostic with declaration fix")
			}
			if len(found.CompanionEdits()) != 0 {
				t.Fatalf("expected no companion Edits for %s, got %+v", tc.name, found.CompanionEdits())
			}
		})
	}

	t.Run("cross-file variable use", func(t *testing.T) {
		var files []*syntax.File
		sources := make(map[*syntax.File][]byte)
		for name, text := range map[string]string{
			"a.go": "package p\nimport \"sync/atomic\"\nvar plain int64\nfunc a() int64 { return atomic.LoadInt64(&plain) }\n",
			"b.go": "package p\nimport \"sync/atomic\"\nfunc b() int64 { return atomic.LoadInt64(&plain) }\n",
		} {
			raw := []byte(text)
			f, err := syntax.Parse(syntax.NewFileBase(name), strings.NewReader(text), nil, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			files = append(files, f)
			sources[f] = raw
		}
		slices.SortFunc(files, func(a, b *syntax.File) int {
			return cmp.Compare(a.Pos().RelFilename(), b.Pos().RelFilename())
		})
		info := &types2.Info{
			Types:      make(map[syntax.Expr]types2.TypeAndValue),
			Defs:       make(map[*syntax.Name]types2.Object),
			Uses:       make(map[*syntax.Name]types2.Object),
			Selections: make(map[*syntax.SelectorExpr]*types2.Selection),
			Scopes:     make(map[syntax.Node]*types2.Scope),
		}
		conf := types2.Config{Importer: checkSrc(t, KindGo, "imp.go", "package p\nimport _ \"sync/atomic\"\n").Importer}
		pkg, err := conf.Check("p", files, info)
		if err != nil {
			t.Fatal(err)
		}
		results := Run(&Input{Pkg: pkg, Info: info, Files: files, Sources: sources, Kind: KindGo, LintCommand: true})
		var found *Fix
		for _, r := range results {
			if r.Rule == "portability::atomic_plain_int64" && len(r.Fixes) == 1 {
				found = &r.Fixes[0]
			}
		}
		if found == nil || len(found.CompanionEdits()) != 0 {
			t.Fatalf("expected declaration-only fix with no companion Edits across files, got %+v", results)
		}
	})
}
