// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package walk

import (
	"go/constant"

	"cmd/compile/internal/ir"
)

// staticMethodName looks up arg in the pre-walk staticMethodNames map.
func staticMethodName(arg ir.Node) (string, bool) {
	if arg == nil || staticMethodNames == nil {
		return "", false
	}
	name, ok := staticMethodNames[arg]
	return name, ok
}

// staticNameProver memoizes proofs that a name is statically defined by a
// string constant during a single analyzePreWalk traversal.
//
// Cache lifetime: a prover is created in analyzePreWalk, used for that
// traversal, and discarded on return. It is never package-level, so it is
// not shared across concurrently compiled functions. Caching is sound
// because cached answers are pure functions of the pre-walk Defn links and
// the ReassignOracle Init snapshot, which do not change during the
// read-only analyzePreWalk traversal. The prover is discarded on return;
// only the final strings in staticMethodNames outlive it.
type staticNameProver struct {
	ro       *ir.ReassignOracle
	cache    map[*ir.Name]staticNameAnswer
	visiting map[*ir.Name]bool
	steps    int64
}

// staticNameAnswer is the result of proving a name. end is the terminal
// node reached by following qualifying Defn links, and ok reports whether
// that chain proves the name statically equal to a string-constant end:
// end is a string constant and no name on the chain from the proved name
// to end was reassigned.
type staticNameAnswer struct {
	end ir.Node
	ok  bool
}

// newStaticNameProver returns a prover backed by ro. The caller owns the
// prover's lifetime: it should be created in analyzePreWalk and discarded
// when that traversal returns (see staticNameProver).
func newStaticNameProver(ro *ir.ReassignOracle) *staticNameProver {
	return &staticNameProver{
		ro:       ro,
		cache:    make(map[*ir.Name]staticNameAnswer),
		visiting: make(map[*ir.Name]bool),
	}
}

// staticMethodNamePreWalk runs only in analyzePreWalk, before walk mutates
// fn. It reports whether arg is statically a string constant, using p to
// prove names.
func staticMethodNamePreWalk(arg ir.Node, p *staticNameProver) (string, bool) {
	if arg == nil {
		return "", false
	}
	if ir.IsConst(arg, constant.String) {
		return constant.StringVal(arg.Val()), true
	}
	name, ok := arg.(*ir.Name)
	if !ok {
		return "", false
	}
	ans := p.proof(name)
	if !ans.ok || ans.end == nil || !ir.IsConst(ans.end, constant.String) {
		return "", false
	}
	return constant.StringVal(ans.end.Val()), true
}

// proof returns the answer for start by iteratively following qualifying
// Defn links from start until it reaches a terminal node, a cached name,
// or a name already being visited (a cycle).
//
// The terminal node is the first node that is not a qualifying *ir.Name
// (see the walk-condition checks below, identical to the old loop), or the
// repeated name when a cycle is detected. In the default (non-name) case,
// end is that terminal node and ok reports whether it is a string constant.
//
// This is equivalent to the old formulation, which followed the same chain
// from arg to a terminal node c and accepted exactly when
// `ro.StaticValue(arg)==c`. For a qualifying chain
// n0 -> n1 -> ... -> nk -> c, StaticValue(arg)==c holds exactly when the
// chain terminates at the string constant c and none of the names on the
// chain were reassigned in the ReassignOracle Init snapshot. proof
// decomposes that conjunction: the terminal case supplies the
// "c is a string constant" part, and the backward unwind below folds in
// !p.ro.Reassigned(path[i]) for each name on the path, only while ok
// remains true, counting each such query in steps. Unwinding backward
// means each path name is cached (path compression) with the answer for
// its own suffix of the chain, so later proofs can stop at the first
// cached name. A visiting-set cycle is not static.
func (p *staticNameProver) proof(start *ir.Name) staticNameAnswer {
	if ans, cached := p.cache[start]; cached {
		return ans
	}

	var path []*ir.Name
	cur := ir.Node(start)
	var end ir.Node
	var ok bool

loop:
	for {
		name, isName := cur.(*ir.Name)
		if !isName {
			end = cur
			ok = cur != nil && ir.IsConst(cur, constant.String)
			break loop
		}
		if ans, cached := p.cache[name]; cached {
			end = ans.end
			ok = ans.ok
			break loop
		}
		if p.visiting[name] {
			end = cur
			ok = false
			break loop
		}
		if name.Class != ir.PAUTO || name.Curfn != ir.CurFunc {
			end = cur
			ok = false
			break loop
		}
		if name.IsClosureVar() || name.Byval() || name.Addrtaken() {
			end = cur
			ok = false
			break loop
		}
		def, isAssign := name.Defn.(*ir.AssignStmt)
		if !isAssign || def.Op() != ir.OAS || !def.Def || def.X != name {
			end = cur
			ok = false
			break loop
		}
		p.visiting[name] = true
		path = append(path, name)
		cur = def.Y
	}

	// Backward unwind: fold in each path name's reassignment status, but
	// only while ok remains true. Once ok is false, every earlier name on
	// the path is also not static, so no further Reassigned queries (or
	// steps) are needed. Cache each name with its suffix answer.
	for i := len(path) - 1; i >= 0; i-- {
		delete(p.visiting, path[i])
		if ok {
			p.steps++
			if p.ro.Reassigned(path[i]) {
				ok = false
			}
		}
		p.cache[path[i]] = staticNameAnswer{end: end, ok: ok}
	}
	return staticNameAnswer{end: end, ok: ok}
}
