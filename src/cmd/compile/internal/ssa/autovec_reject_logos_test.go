// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ssa

import (
	"bytes"
	"cmd/compile/internal/types"
	"cmd/internal/src"
	"internal/testenv"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLogosAutovecRejectReasons(t *testing.T) {
	autovecTestSettings(t)
	for _, test := range []struct {
		name, want string
		change     func(fun)
	}{
		{"multiple backedges", "two predecessors", func(f fun) {
			body := f.blocks["body"]
			body.Kind = BlockIf
			body.SetControl(f.values["cond"])
			latch := f.f.NewBlock(BlockPlain)
			body.AddEdgeTo(latch)
			latch.AddEdgeTo(f.blocks["header"])
			f.values["index"].AddArg(f.values["next"])
			f.values["loopmem"].AddArg(f.values["store"])
		}},
		{"inclusive bound", "less-than test", func(f fun) {
			f.values["cond"].Op = OpLeq64
		}},
		{"non-phi index", "index is not", func(f fun) {
			f.values["cond"].SetArg(0, f.values["zero"])
		}},
		{"early exit", "control flow", func(f fun) {
			body := f.blocks["body"]
			body.Kind = BlockIf
			body.SetControl(body.NewValue2(src.NoXPos, OpEq32, f.f.Config.Types.Bool, f.values["load"], f.values["delta"]))
			exit := f.f.NewBlock(BlockExit)
			exit.SetControl(f.values["store"])
			body.AddEdgeTo(exit)
		}},
		{"stride before operation", "induction step", func(f fun) {
			f.values["one"].AuxInt = 2
			f.values["sum"].Op = OpDiv32u
		}},
		{"two stores", "single store", func(f fun) {
			store := f.blocks["body"].NewValue3A(src.NoXPos, OpStore, types.TypeMem, f.f.Config.Types.UInt32, f.values["srcaddr"], f.values["delta"], f.values["store"])
			f.values["loopmem"].SetArg(1, store)
		}},
		{"boolean element", "unsupported element type", func(f fun) {
			b := f.f.Config.Types.Bool
			ptr := types.NewPtr(b)
			f.values["dst"].Type, f.values["dstaddr"].Type = ptr, ptr
			f.values["dstaddr"].SetArg(1, f.values["index"])
			f.values["store"].Aux = b
			f.values["store"].SetArg(1, f.values["cond"])
		}},
		{"varying bound", "loop-invariant", func(f fun) {
			limit := f.blocks["header"].NewValue2(src.NoXPos, OpSub64, f.f.Config.Types.Int64, f.values["limit"], f.values["index"])
			f.values["cond"].SetArg(1, limit)
		}},
		{"fixed destination", "store address", func(f fun) {
			f.values["store"].SetArg(0, f.values["dst"])
		}},
		{"nested source address", "load address", func(f fun) {
			f.values["load"].SetArg(0, f.values["src"])
		}},
		{"load memory", "load does not read loop memory", func(f fun) {
			mem := f.blocks["body"].NewValue1(src.NoXPos, OpCopy, types.TypeMem, f.values["loopmem"])
			f.values["load"].SetArg(1, mem)
		}},
		{"reduction", "neither invariant nor defined in the body", func(f fun) {
			phi := f.blocks["header"].NewValue2(src.NoXPos, OpPhi, f.f.Config.Types.UInt32, f.values["delta"], f.values["sum"])
			f.values["sum"].SetArg(1, phi)
		}},
		{"division", "unsupported operation: Div32u", func(f fun) {
			f.values["sum"].Op = OpDiv32u
		}},
		{"dynamic shift", "shift count", func(f fun) {
			f.values["sum"].Op = OpLsh32x64
			f.values["sum"].SetArg(1, f.values["index"])
		}},
		{"nil check", "outside the store expression", func(f fun) {
			f.blocks["body"].NewValue2(src.NoXPos, OpNilCheck, f.f.Config.Types.UInt32Ptr, f.values["src"], f.values["loopmem"])
		}},
		{"observed condition", "outside use", func(f fun) {
			exit := f.blocks["exit"]
			typ := &f.f.Config.Types
			zero := exit.NewValue0I(src.NoXPos, OpConst32, typ.UInt32, 0)
			value := exit.NewValue3(src.NoXPos, OpCondSelect, typ.UInt32, f.values["delta"], zero, f.values["cond"])
			exit.SetControl(exit.NewValue3A(src.NoXPos, OpStore, types.TypeMem, typ.UInt32, f.values["dst"], value, f.values["loopmem"]))
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fn := autovecTestLoop(t, "amd64")
			test.change(fn)
			f, h := fn.f, fn.blocks["header"]
			f.pass = &pass{debug: 1}
			CheckFunc(f)
			before := f.String()
			if !autovecLoopHeader(f, h) {
				t.Fatal("missed loop header")
			}
			if p, reason := autovecMatch(f, h); p != nil || !strings.Contains(reason, test.want) {
				t.Fatalf("matched = %t, reason = %q, want rejection containing %q", p != nil, reason, test.want)
			}
			autovec(f)
			CheckFunc(f)
			if f.String() != before {
				t.Fatal("diagnostics changed the rejected loop")
			}
		})
	}
}

func TestLogosAutovecLoopHeaders(t *testing.T) {
	c := testConfigArch(t, "amd64")
	typ := &c.config.Types
	fn := c.Fun("entry",
		Bloc("entry",
			Valu("mem", OpInitMem, types.TypeMem, 0, nil),
			Valu("n", OpArg, typ.Int64, 0, nil),
			Valu("zero", OpConst64, typ.Int64, 0, nil),
			Valu("one", OpConst64, typ.Int64, 1, nil),
			Valu("positive", OpLess64, typ.Bool, 0, nil, "zero", "n"),
			If("positive", "left", "right")),
		Bloc("left", Goto("join")),
		Bloc("right", Goto("join")),
		Bloc("join",
			Valu("start", OpPhi, typ.Int64, 0, nil, "zero", "one"),
			Valu("enter", OpLess64, typ.Bool, 0, nil, "start", "n"),
			If("enter", "header", "exit")),
		Bloc("header",
			Valu("index", OpPhi, typ.Int64, 0, nil, "start", "next"),
			Valu("more", OpLess64, typ.Bool, 0, nil, "index", "n"),
			If("more", "body", "exit")),
		Bloc("body",
			Valu("next", OpAdd64, typ.Int64, 0, nil, "index", "one"),
			Goto("header")),
		Bloc("exit", Exit("mem")))
	CheckFunc(fn.f)
	for _, b := range fn.f.Blocks {
		if autovecLoopHeader(fn.f, b) != (b == fn.blocks["header"]) {
			t.Fatalf("wrong loop classification for %s", b)
		}
	}
	if p, reason := autovecMatch(fn.f, fn.blocks["header"]); p != nil || !strings.Contains(reason, "memory phi") {
		t.Fatalf("storeless loop: matched = %t, reason = %q, want missing memory phi", p != nil, reason)
	}
}

func TestLogosAutovecDiagnostics(t *testing.T) {
	testenv.MustHaveGoBuild(t)
	const source = `package maps
func Add(dst, src []uint32, delta uint32) {
	if len(dst) > len(src) { return }
	for i := range dst { dst[i] = src[i] + delta }
}
func Scale(dst []uint64, factor uint64) {
	for i := range dst { dst[i] *= factor }
}
`
	dir := t.TempDir()
	file, obj := filepath.Join(dir, "maps.go"), filepath.Join(dir, "maps.o")
	if err := os.WriteFile(file, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	const diagnostics = "-d=ssa/autovec/debug=1"
	compile := func(experiment string, flags ...string) ([]byte, string) {
		t.Helper()
		args := append([]string{"tool", "compile", "-p", "maps", "-o", obj}, flags...)
		cmd := testenv.CleanCmdEnv(testenv.Command(t, testenv.GoToolPath(t), append(args, file)...))
		cmd.Env = append(cmd.Env, "GOENV=off", "GOWORK=off", "GOTOOLCHAIN=local", "GOFLAGS=", "GOCOMPILEDEBUG=", "GOOS=linux", "GOARCH=amd64", "GOAMD64=v3", "GOEXPERIMENT="+experiment)
		report, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("compile: %v\n%s", err, report)
		}
		object, err := os.ReadFile(obj)
		if err != nil {
			t.Fatal(err)
		}
		return object, string(report)
	}
	plain, report := compile("simd")
	if report != "" {
		t.Fatalf("unexpected diagnostics with debug off: %s", report)
	}
	debug, report := compile("simd", diagnostics)
	if !bytes.Equal(plain, debug) {
		t.Error("autovec diagnostics changed the compiled object")
	}
	if strings.Count(report, "autovectorized ") != 1 || strings.Count(report, "autovec rejected loop") != 1 || !strings.Contains(report, "unsupported operation: Mul64") {
		t.Fatalf("want one guarded vector loop and one unsupported multiply, got:\n%s", report)
	}
	if _, report := compile("nosimd", diagnostics); report != "" {
		t.Fatalf("feature-disabled functions counted as candidates: %s", report)
	}
}
