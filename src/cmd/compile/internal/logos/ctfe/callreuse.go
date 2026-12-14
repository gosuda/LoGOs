// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ctfe

import (
	"cmd/compile/internal/syntax"
	"math/big"
)

const (
	minReuseSteps = 32
	maxReuseCalls = 32
)

type callKey struct {
	body   *syntax.BlockStmt
	caller int64
	result Kind
	args   [2]struct {
		name string
		kind Kind
		bits uint64
	}
}

type callResult struct {
	steps    int
	bits     uint64
	constant bool
}

type callMemo struct {
	host  Host
	reads uint64
	calls *callTable
}

type callTable struct {
	first  callKey
	result callResult
	many   map[callKey]callResult
}

func (t *callTable) lookup(key *callKey) (callResult, bool) {
	if t == nil {
		return callResult{}, false
	}
	if t.many == nil {
		return t.result, t.first == *key
	}
	hit, found := t.many[*key]
	return hit, found
}

func (m *callMemo) Resolve(id *syntax.Name) Entity {
	m.reads++
	return m.host.Resolve(id)
}

func (m *callMemo) ResolveSel(sel *syntax.SelectorExpr) Entity {
	m.reads++
	return m.host.ResolveSel(sel)
}

func (m *callMemo) TypeOf(x syntax.Expr) *Type {
	m.reads++
	return m.host.TypeOf(x)
}

func reusableType(t *Type) bool {
	if t == nil || t.Named != "" || t.PkgPath != "" || t.Opaque || t.Impure != "" {
		return false
	}
	return t.Kind == KBool || isInteger(t.Kind) && !isUntyped(t.Kind) && t.Kind != KUintptr
}

func scalarBits(v Value) (uint64, bool) {
	if v.typ.Kind == KBool {
		if v.bval {
			return 1, true
		}
		return 0, true
	}
	if v.ival == nil {
		return 0, false
	}
	if isSigned(v.typ.Kind) {
		return uint64(v.ival.Int64()), v.ival.IsInt64()
	}
	return v.ival.Uint64(), v.ival.IsUint64()
}

func (r callResult) value(t *Type) Value {
	if t.Kind == KBool {
		return Value{typ: t, constant: r.constant, bval: r.bits != 0}
	}
	if isSigned(t.Kind) {
		return intValue(big.NewInt(int64(r.bits)), t, r.constant)
	}
	return intValue(new(big.Int).SetUint64(r.bits), t, r.constant)
}

func (e *evaluator) reusableSignature(fn *Func) bool {
	if !fn.Const || fn.Variadic || len(fn.Params) > len(callKey{}.args) || e.inSwitch != 0 {
		return false
	}
	if len(fn.Results) != 1 || !reusableType(fn.Results[0]) {
		return false
	}
	return len(fn.ResultNames) == 0 || fn.ResultNames[0] == ""
}

func (e *evaluator) reuseKey(fr *frame) (callKey, bool) {
	fn := fr.fn
	var key callKey
	if !e.reusableSignature(fn) {
		return key, false
	}
	key.body = fn.Body
	key.result = fn.Results[0].Kind
	for i, p := range fn.Params {
		name := p.Decl.Value
		if !reusableType(p.Type) {
			return key, false
		}
		v := fr.scopes[0][name]
		if v.typ != p.Type {
			return key, false
		}
		bits, ok := scalarBits(v)
		if !ok {
			return key, false
		}
		key.args[i].name = name
		key.args[i].kind = p.Type.Kind
		key.args[i].bits = bits
	}
	return key, true
}

func (e *evaluator) execCallBody(fr *frame, pos syntax.Pos, args []Value) (flow, error) {
	key, ok := e.reuseKey(fr)
	var caller callerSize
	var capture *callerSize
	if ok {
		capture = &caller
	}
	if err := e.stepWithCaller(pos, capture); err != nil {
		return flow{}, err
	}
	if !ok || caller.composite {
		return e.execBlock(fr, fr.fn.Body)
	}
	key.caller = caller.bytes
	if e.memo == nil {
		e.memo = &callMemo{host: e.h}
		e.h = e.memo
	}
	m := e.memo
	if hit, found := m.calls.lookup(&key); found {
		if hit.steps > e.cfg.MaxSteps-e.steps {
			return e.execBlock(fr, fr.fn.Body)
		}
		e.steps += hit.steps
		v := hit.value(fr.fn.Results[0])
		if len(args) == 0 {
			return flow{returned: true, values: []Value{v}}, nil
		}
		args[0] = v
		return flow{returned: true, values: args[:1:1]}, nil
	}
	start, reads := e.steps, m.reads
	f, err := e.execBlock(fr, fr.fn.Body)
	if err == nil {
		m.admit(&key, &f, e.steps-start, reads)
	}
	return f, err
}

func (m *callMemo) admit(key *callKey, f *flow, cost int, reads uint64) {
	if !f.returned || len(f.values) != 1 || m.reads != reads || cost < minReuseSteps {
		return
	}
	if m.calls != nil && len(m.calls.many) >= maxReuseCalls {
		return
	}
	v := f.values[0]
	bits, ok := scalarBits(v)
	if !ok {
		return
	}
	result := callResult{steps: cost, bits: bits, constant: v.constant}
	if m.calls == nil {
		m.calls = &callTable{first: *key, result: result}
		return
	}
	t := m.calls
	if t.many == nil {
		if t.first == *key {
			t.result = result
			return
		}
		t.many = map[callKey]callResult{t.first: t.result}
	}
	t.many[*key] = result
}
