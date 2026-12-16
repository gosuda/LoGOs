// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package types2

import (
	"slices"

	"cmd/compile/internal/syntax"

	. "internal/types/errors"
)

type logosCtForwardKind uint8

const (
	logosCtNotForwarded logosCtForwardKind = iota
	logosCtFuncForward
	logosCtMethodForward
)

type logosCtForward struct {
	site   *syntax.Name
	param  *TypeParam
	target *Func
	kind   logosCtForwardKind
}

func (check *Checker) logosCtForwarders() map[*Func]logosCtForwardKind {
	if !check.conf.Logos || check.Uses == nil || check.Instances == nil {
		return nil
	}
	var fns []*Func
	for obj, di := range check.objMap {
		fn, ok := obj.(*Func)
		if !ok || di == nil || di.fdecl == nil || di.fdecl.Body == nil {
			continue
		}
		sig := fn.Signature()
		if (sig.TypeParams().Len() == 0 && sig.RecvTypeParams().Len() == 0) || LogosUsesComptime(di.fdecl, di.file) {
			continue
		}
		fns = append(fns, fn)
	}
	slices.SortFunc(fns, func(a, b *Func) int { return cmpPos(a.pos, b.pos) })
	forwards := make(map[*Func]logosCtForwardKind)
	for found := true; found; {
		found = false
		for _, fn := range fns {
			if fn.Signature().Recv() != nil || forwards[fn] == logosCtMethodForward {
				continue
			}
			if f, ok := check.logosCtFirstForward(check.objMap[fn].fdecl.Body, forwards, forwards[fn]); ok {
				forwards[fn] = f.kind
				found = true
			}
		}
	}
	for _, fn := range fns {
		check.logosCtCheckForwarding(fn, forwards)
	}
	return forwards
}

func (check *Checker) logosCtCheckForwarding(fn *Func, forwards map[*Func]logosCtForwardKind) {
	method := fn.Signature().Recv() != nil
	if !method && (forwards[fn] == logosCtNotForwarded || !fn.Exported() || check.pkg.name == "main") {
		return
	}
	f, ok := check.logosCtFirstForward(check.objMap[fn].fdecl.Body, forwards, logosCtNotForwarded)
	if !ok {
		return
	}
	kind := "comptime generic"
	if forwards[f.target] != logosCtNotForwarded {
		kind = "forwarding function"
	}
	if method {
		check.errorf(f.site, InvalidPkgUse, "[comptime::generic_targ] method %s cannot instantiate %s %s with type parameter %s", fn.name, kind, f.target.name, f.param.obj.name)
		return
	}
	check.errorf(f.site, InvalidPkgUse, "[comptime::exported_forwarder] exported function %s forwards type parameter %s to %s %s; a caller in another package cannot instantiate it", fn.name, f.param.obj.name, kind, f.target.name)
}

func (check *Checker) logosCtFirstForward(body *syntax.BlockStmt, forwards map[*Func]logosCtForwardKind, after logosCtForwardKind) (logosCtForward, bool) {
	var out logosCtForward
	syntax.Inspect(body, func(n syntax.Node) bool {
		if out.site != nil {
			return false
		}
		name, ok := n.(*syntax.Name)
		if !ok {
			return true
		}
		callee, _ := check.Uses[name].(*Func)
		if callee == nil {
			return true
		}
		var param *TypeParam
		if recv := callee.Signature().Recv(); recv != nil {
			if !check.LogosCtDirectCalls[name] {
				return true
			}
			param = LogosCtForwardedParam(recv.Type())
		}
		if param == nil {
			param = logosCtFirstParam(check.Instances[name].TypeArgs.list()...)
		}
		if param == nil {
			return true
		}
		origin := callee.Origin()
		kind := forwards[origin]
		if kind == logosCtNotForwarded {
			if !check.logosCtComptimeTarget(origin) {
				return true
			}
			kind = logosCtFuncForward
			if origin.Signature().Recv() != nil {
				kind = logosCtMethodForward
			}
		}
		if kind <= after {
			return true
		}
		out = logosCtForward{site: name, param: param, target: origin, kind: kind}
		return false
	})
	return out, out.site != nil
}

// logosCtComptimeTarget reports whether fn is a comptime generic of this
// package or of an imported loGo/s package.
func (check *Checker) logosCtComptimeTarget(fn *Func) bool {
	if di := check.objMap[fn]; di != nil && di.fdecl != nil {
		return di.fdecl.Body != nil && LogosUsesComptime(di.fdecl, di.file)
	}
	if fn.pkg == nil || fn.pkg == check.pkg {
		return false
	}
	return check.logosIsComptimeGeneric(fn)
}

// LogosCtForwardedParam returns the first type parameter that t holds,
// reading t in source order: t itself, or any element, key, field,
// parameter, result, method, embedded type or type argument of a pointer,
// slice, array, map, channel, option, const view, tuple, struct, function,
// interface, alias or instantiated named type. An instantiation of a comptime
// generic or of a forwarding function forwards when one of its type
// arguments holds a type parameter (SPEC 2.5, T-205); the checker and the
// lowering classify forwarding functions with this one rule.
func LogosCtForwardedParam(t Type) *TypeParam {
	switch t := t.(type) {
	case *TypeParam:
		return t
	case *Alias:
		return LogosCtForwardedParam(Unalias(t))
	case *Pointer:
		return LogosCtForwardedParam(t.base)
	case *Slice:
		return LogosCtForwardedParam(t.elem)
	case *Array:
		return LogosCtForwardedParam(t.elem)
	case *Chan:
		return LogosCtForwardedParam(t.elem)
	case *Option:
		return LogosCtForwardedParam(t.Elem)
	case *ConstView:
		return LogosCtForwardedParam(t.Elem)
	case *ReadonlyDescendants:
		return LogosCtForwardedParam(t.Elem)
	case *Map:
		return logosCtFirstParam(t.key, t.elem)
	case *LogosTuple:
		return logosCtFirstParam(t.types...)
	case *Struct:
		return logosCtVarsParam(t.fields)
	case *Signature:
		if t.params != nil {
			if param := logosCtVarsParam(t.params.vars); param != nil {
				return param
			}
		}
		if t.results != nil {
			return logosCtVarsParam(t.results.vars)
		}
	case *Interface:
		for _, m := range t.methods {
			if param := LogosCtForwardedParam(m.typ); param != nil {
				return param
			}
		}
		return logosCtFirstParam(t.embeddeds...)
	case *Named:
		return logosCtFirstParam(t.TypeArgs().list()...)
	}
	return nil
}

func logosCtFirstParam(types ...Type) *TypeParam {
	for _, t := range types {
		if param := LogosCtForwardedParam(t); param != nil {
			return param
		}
	}
	return nil
}

func logosCtVarsParam(vars []*Var) *TypeParam {
	for _, v := range vars {
		if param := LogosCtForwardedParam(v.typ); param != nil {
			return param
		}
	}
	return nil
}
