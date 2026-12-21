// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build linux

package ssa

import (
	"bytes"
	"cmd/compile/internal/types"
	"cmd/internal/src"
	"fmt"
	"internal/testenv"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func pageBenchLoops(c *Conf, cache *Cache, loops, depth int) (*Func, *Block) {
	cache.Reset()
	f := c.config.NewFunc(c.Frontend(), cache)
	f.ABIDefault = f.Config.ABI1
	f.pass = &emptyPass
	entry := f.NewBlock(BlockPlain)
	f.Entry = entry
	typ, pos := &f.Config.Types, src.NoXPos
	mem := entry.NewValue0(pos, OpInitMem, types.TypeMem)
	data := entry.NewValue0(pos, OpArg, typ.UInt32Ptr)
	limit := entry.NewValue0(pos, OpArg, typ.Int64)
	delta := entry.NewValue0(pos, OpArg, typ.UInt32)
	zero := entry.NewValue0I(pos, OpConst64, typ.Int64, 0)
	one := entry.NewValue0I(pos, OpConst64, typ.Int64, 1)
	shift := entry.NewValue0I(pos, OpConst64, typ.UInt64, 2)
	var header *Block
	prev := entry
	for range loops {
		header = f.NewBlock(BlockIf)
		body := f.NewBlock(BlockPlain)
		prev.AddEdgeTo(header)
		header.AddEdgeTo(body)
		body.AddEdgeTo(header)
		index := header.NewValue1(pos, OpPhi, typ.Int64, zero)
		mem = header.NewValue1(pos, OpPhi, types.TypeMem, mem)
		header.SetControl(header.NewValue2(pos, OpLess64, typ.Bool, index, limit))
		offset := body.NewValue2(pos, OpLsh64x64, typ.Int64, index, shift)
		ptr := body.NewValue2(pos, OpAddPtr, typ.UInt32Ptr, data, offset)
		x, y := body.NewValue2(pos, OpLoad, typ.UInt32, ptr, mem), delta
		for range depth {
			x, y = body.NewValue2(pos, OpAdd32, typ.UInt32, x, y), x
		}
		mem.AddArg(body.NewValue3A(pos, OpStore, types.TypeMem, typ.UInt32, ptr, x, mem))
		index.AddArg(body.NewValue2(pos, OpAdd64, typ.Int64, index, one))
		prev = header
	}
	exit := f.NewBlock(BlockExit)
	header.AddEdgeTo(exit)
	exit.SetControl(mem)
	return f, header
}

func BenchmarkSequentialMatch(b *testing.B) {
	for _, loops := range []int{8, 32, 64} {
		b.Run(strconv.Itoa(loops), func(b *testing.B) {
			f, last := pageBenchLoops(testConfig(b), new(Cache), loops, 1)
			for _, h := range f.Blocks {
				if h == last {
					break
				}
				if p, _ := autovecMatch(f, h); p != nil {
					p.rewrite()
				}
			}
			if n := autovecVectorStores(f); n != loops-1 {
				b.Fatalf("rewrote %d loops, want %d", n, loops-1)
			}
			f.Sdom()
			b.ReportAllocs()
			for b.Loop() {
				if p, reason := autovecMatch(f, last); p == nil {
					b.Fatalf("last loop did not match: %s", reason)
				}
			}
		})
	}
}

func BenchmarkPageRewrite(b *testing.B) {
	c, cache := testConfig(b), new(Cache)
	var f *Func
	b.ReportAllocs()
	for b.Loop() {
		var h *Block
		f, h = pageBenchLoops(c, cache, 1, 32)
		p, reason := autovecMatch(f, h)
		if p == nil {
			b.Fatalf("shared expression did not match: %s", reason)
		}
		p.rewrite()
	}
	if n := autovecVectorStores(f); n != 1 {
		b.Fatalf("vector stores = %d, want 1", n)
	}
}

func BenchmarkPageLengths(b *testing.B) {
	testenv.MustHaveGoBuild(b)
	testenv.MustHaveExec(b)
	dir := b.TempDir()
	var source strings.Builder
	source.WriteString(autovecPageChild)
	for _, size := range []int{1, 2, 4, 8} {
		fmt.Fprintf(&source, autovecPageKernel, size*8, size*8)
	}
	main, exe := filepath.Join(dir, "main.go"), filepath.Join(dir, "child")
	if err := os.WriteFile(main, []byte(source.String()), 0600); err != nil {
		b.Fatal(err)
	}
	build := testenv.CleanCmdEnv(testenv.Command(b, testenv.GoToolPath(b), "build", "-o", exe, main))
	build.Env = append(build.Env, "CGO_ENABLED=0", "GOENV=off", "GOWORK=off", "GOTOOLCHAIN=local")
	if out, err := build.CombinedOutput(); err != nil {
		b.Fatalf("build: %v\n%s", err, out)
	}
	for _, size := range []int{1, 2, 4, 8} {
		b.Run(fmt.Sprintf("uint%d", size*8), func(b *testing.B) {
			const lengths = 34
			page := os.Getpagesize()
			stride := 10 * page
			path := filepath.Join(dir, "witness")
			dst := 2*page - 3*size + 1
			args := []string{path, strconv.Itoa(size), "0", "0", strconv.Itoa(dst), strconv.Itoa(5*page - 5*size + 3), strconv.Itoa(8*page - 7*size + 5), "0", "0", "0", "false", strconv.Itoa(lengths)}
			initial := make([]byte, lengths*stride)
			want := make([]byte, len(initial))
			for n := range lengths {
				for j := range n {
					want[n*stride+dst+j*size] = 37
				}
			}
			run := func(n, count int) []byte {
				if err := os.WriteFile(path, initial[:count*stride], 0600); err != nil {
					b.Fatal(err)
				}
				args[3], args[9] = strconv.Itoa(n), strconv.Itoa(n)
				out, err := testenv.Command(b, exe, args...).CombinedOutput()
				if err != nil {
					b.Fatalf("child: %v\n%s", err, out)
				}
				return out
			}
			batch := bytes.Count(run(0, lengths), []byte("index="))
			if batch != 1 && batch != lengths {
				b.Fatalf("unexpected length count %d", batch)
			}
			execs := 0
			b.ReportAllocs()
			for b.Loop() {
				for n := 0; n < lengths; n += batch {
					out := run(n, batch)
					execs++
					reader := bytes.NewReader(out)
					var base uint64
					if _, err := fmt.Fscanf(reader, "base=%x\n", &base); err != nil {
						b.Fatalf("missing base: %s", out)
					}
					for j := range batch {
						var index int
						if _, err := fmt.Fscanf(reader, "index=%d\n", &index); err != nil || index != n+j {
							b.Fatalf("bad progress for length %d: %s", n+j, out)
						}
					}
					got, err := os.ReadFile(path)
					if err != nil || reader.Len() != 0 || !bytes.Equal(got, want[n*stride:(n+batch)*stride]) {
						b.Fatalf("bad witness or output for length %d: %v\n%s", n, err, out)
					}
				}
			}
			b.ReportMetric(float64(execs)/float64(b.N), "execs/width")
		})
	}
}
