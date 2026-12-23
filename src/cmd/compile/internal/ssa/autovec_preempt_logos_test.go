// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ssa

import (
	"internal/buildcfg"
	"testing"
)

func TestLogosAutovecVectorBackedgeIsPreemptible(t *testing.T) {
	autovecTestSettings(t)
	for _, arch := range []string{"amd64", "arm64"} {
		t.Run(arch, func(t *testing.T) {
			fn := autovecTestLoop(t, arch)
			f := fn.f
			outer, done := f.NewBlock(BlockPlain), f.NewBlock(BlockExit)
			exit, header := fn.blocks["exit"], fn.blocks["header"]
			f.Entry.Succs[0] = Edge{outer, 0}
			outer.Preds = append(outer.Preds, Edge{f.Entry, 0})
			outer.Succs = append(outer.Succs, Edge{header, 0})
			header.Preds[0] = Edge{outer, 0}
			exit.AddEdgeTo(outer)
			exit.AddEdgeTo(done)
			v := fn.values
			done.SetControl(v["loopmem"])
			mem := outer.NewValue2(outer.Pos, OpPhi, v["mem"].Type, v["mem"], v["loopmem"])
			v["loopmem"].SetArg(0, mem)
			rep := outer.NewValue1(outer.Pos, OpPhi, v["zero"].Type, v["zero"])
			next := exit.NewValue2(exit.Pos, OpAdd64, rep.Type, rep, v["one"])
			rep.AddArg(next)
			exit.resetWithControl(BlockIf, exit.NewValue2(exit.Pos, OpLess64, f.Config.Types.Bool, next, v["limit"]))
			f.invalidateCFG()
			CheckFunc(f)
			autovec(f)
			CheckFunc(f)

			var store, group *Value
			for _, block := range f.Blocks {
				for _, val := range block.Values {
					if val.Op != OpStore || val == v["store"] {
						continue
					}
					if val.Args[1].Type.IsSIMD() {
						store = val
					} else {
						group = val
					}
				}
			}
			if autovecVectorStores(f) != 1 || group == nil {
				t.Fatal("want one vector store and a scalar page group")
			}
			body := store.Block
			if store.Args[2].Op != OpPhi || store.Args[2].Block != body.Succs[0].b {
				t.Fatal("vector store does not use the vector loop memory phi")
			}

			var resched *pass
			for i := range passes {
				if passes[i].name == "insert resched checks" {
					resched = &passes[i]
					break
				}
			}
			if resched == nil || resched.disabled == buildcfg.Experiment.PreemptibleLoops {
				t.Fatal("reschedule pass does not match preemptibleloops setting")
			}
			if resched.disabled {
				if body.Succs[0].b != store.Args[2].Block || autovecPreemptionProblem(store) == "" {
					t.Fatal("disabled experiment instrumented the vector backedge")
				}
				insertLoopReschedChecks(f)
			} else {
				resched.fn(f)
			}
			CheckFunc(f)
			if problem := autovecPreemptionProblem(store); problem != "" {
				t.Fatal(problem)
			}

			guard := body.Succs[0].b
			guard.swapSuccessors()
			guard.Reset(BlockFirst)
			deadcode(f)
			CheckFunc(f)
			for _, latch := range []*Block{exit, group.Block} {
				if !autovecReschedules(latch.Succs[0].b) {
					t.Fatal("negative control lost an outer repetition or page-group check")
				}
			}
			if got := autovecPreemptionProblem(store); got != "vector backedge does not pass through a reschedule check" {
				t.Fatalf("negative control: want missing vector check, got %q", got)
			}
		})
	}
}

func autovecReschedules(test *Block) bool {
	if test.Kind != BlockIf || test.Controls[0].Op != OpLess64U {
		return false
	}
	for _, v := range test.Succs[0].b.Values {
		if v.Op == OpStaticCall && v.Aux.(*AuxCall).Fn.Name == "goschedguarded" {
			return true
		}
	}
	return false
}

func autovecPreemptionProblem(store *Value) string {
	if store.Op != OpStore || !store.Args[1].Type.IsSIMD() {
		return "vector store disappeared after reschedule insertion"
	}
	mem := store.Args[2]
	test := store.Block.Succs[0].b
	if !autovecReschedules(test) {
		return "vector backedge does not pass through a reschedule check"
	}
	sched := test.Succs[0].b
	if mem.Op != OpPhi || test.Succs[1].b != mem.Block || sched.Kind != BlockPlain || sched.Succs[0].b != mem.Block {
		return "vector reschedule check does not rejoin the vector header"
	}
	fast, slow := mem.Args[test.Succs[1].i], mem.Args[sched.Succs[0].i]
	if fast != store || slow.Op != OpSelectN || slow.Args[0].Block != sched {
		return "vector memory phi does not merge fast and rescheduled backedges"
	}
	call := slow.Args[0]
	if call.Op != OpStaticCall || call.Aux.(*AuxCall).Fn.Name != "goschedguarded" || call.Args[0] != store {
		return "vector backedge does not call goschedguarded with the stored memory"
	}
	if !slow.Type.IsMemory() || slow.AuxInt != int64(call.Type.NumFields()-1) {
		return "vector rescheduled backedge does not select the memory result of goschedguarded"
	}
	return ""
}
