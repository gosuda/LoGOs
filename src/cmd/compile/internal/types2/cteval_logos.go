// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package types2

import "cmd/compile/internal/syntax"

type logosCtSlot struct {
	v     *Var
	field string
}

func (s logosCtSlot) load(values logosCtValues) logosCtFact {
	fact := values[s.v]
	if s.field != "" {
		return logosCtFact{typ: fact.fields[s.field]}
	}
	return fact
}

func (b *logosCtBlock) save(src logosCtSlot) *Var {
	tmp := new(Var)
	b.add(logosCtStep{writes: []logosCtWrite{{dst: tmp, src: src, decl: true}}})
	return tmp
}

type logosCtField struct {
	typ Type
	tmp *Var
}

type logosCtFields map[string]logosCtField

func (fields logosCtFields) snapshot(values logosCtValues) map[string]Type {
	var result map[string]Type
	for field, fact := range fields {
		typ := fact.typ
		if fact.tmp != nil {
			typ = values[fact.tmp].typ
			delete(values, fact.tmp)
		}
		if typ != nil {
			if result == nil {
				result = make(map[string]Type, len(fields))
			}
			result[field] = typ
		}
	}
	return result
}

func logosCtCallbackStruct(t Type) *Struct {
	st, _ := t.Underlying().(*Struct)
	if st != nil {
		for i := range st.NumFields() {
			if opt := logosAsOption(st.Field(i).Type()); opt != nil {
				if _, ok := opt.Elem.Underlying().(*Signature); ok {
					return st
				}
			}
		}
	}
	return nil
}

func (f *logosCtFlow) assignedStruct(left syntax.Expr, lit *syntax.CompositeLit) *Struct {
	name, _ := syntax.Unparen(left).(*syntax.Name)
	if name == nil {
		return nil
	}
	v := logosCtTrackedVar(f.info.ObjectOf(name))
	if v == nil {
		return nil
	}
	t := v.Type()
	if opt := logosAsOption(t); opt != nil {
		t = opt.Elem
	}
	if logosCtCallbackStruct(t) == nil {
		return nil
	}
	if src := f.info.TypeOf(lit); src != nil {
		st, _ := src.Underlying().(*Struct)
		return st
	}
	return nil
}

func (f *logosCtFlow) evalAssigned(b *logosCtBlock, left, value syntax.Expr) (*logosCtBlock, logosCtFields) {
	lit, ok := syntax.Unparen(value).(*syntax.CompositeLit)
	if !ok {
		return f.eval(b, value), nil
	}
	st := f.assignedStruct(left, lit)
	if st == nil || len(f.info.LogosSpreads[lit]) != 0 {
		return f.eval(b, value), nil
	}
	defaults := f.info.LogosFieldDefaults[st]
	defaulted := make(map[string]bool, len(defaults))
	for _, d := range defaults {
		defaulted[d.Field] = true
	}
	var fields logosCtFields
	for i := range st.NumFields() {
		field := st.Field(i)
		if logosAsOption(field.Type()) == nil {
			continue
		}
		if fields == nil {
			fields = make(logosCtFields)
		}
		var fact logosCtField
		if !defaulted[field.Name()] {
			fact.typ = Typ[UntypedNil]
		}
		fields[field.Id()] = fact
	}
	b = f.eval(b, lit.Type)
	for i, elem := range lit.ElemList {
		b = f.eval(b, elem)
		field, expr := f.literalField(st, i, elem)
		if field == nil {
			fields = nil
			continue
		}
		id := field.Id()
		if _, tracked := fields[id]; tracked {
			typ, source := f.optionSource(logosAsOption(field.Type()), expr)
			fact := logosCtField{typ: typ}
			if source.v != nil {
				fact.tmp = b.save(source)
			}
			fields[id] = fact
		}
	}
	return b, fields
}

func (f *logosCtFlow) literalField(st *Struct, i int, elem syntax.Expr) (*Var, syntax.Expr) {
	switch e := elem.(type) {
	case *syntax.KeyValueExpr:
		key, _ := e.Key.(*syntax.Name)
		field, _ := f.info.Uses[key].(*Var)
		return field, e.Value
	case *syntax.SpreadExpr:
		return nil, nil
	}
	if i >= st.NumFields() {
		return nil, nil
	}
	return st.Field(i), elem
}

func (f *logosCtFlow) directField(sel *syntax.SelectorExpr) (*Var, *Var) {
	name, _ := syntax.Unparen(sel.X).(*syntax.Name)
	v, _ := f.info.Uses[name].(*Var)
	s := f.info.Selections[sel]
	if !f.locals[v] || s == nil || s.Kind() != FieldVal || len(s.Index()) != 1 || s.Indirect() || logosAsOption(v.Type()) != nil {
		return nil, nil
	}
	return v, s.Obj().(*Var)
}

func (f *logosCtFlow) writeField(step *logosCtStep, sel *syntax.SelectorExpr, rhs syntax.Expr) *logosCtWrite {
	v, field := f.directField(sel)
	if field == nil {
		f.expose(step, sel.X)
		return nil
	}
	opt := logosAsOption(field.Type())
	if opt == nil {
		return nil
	}
	typ, source := f.optionSource(opt, rhs)
	w := logosCtWrite{dst: v, field: field.Id(), src: source}
	w.typ = typ
	w.wrap = typ == Typ[Bool] && source.v != nil
	step.writes = append(step.writes, w)
	return &step.writes[len(step.writes)-1]
}

func logosCtPointer(t Type) bool {
	_, ok := t.Underlying().(*Pointer)
	return ok
}

func (f *logosCtFlow) pointerSource(e syntax.Expr) (Type, logosCtSlot) {
	if e == nil {
		return nil, logosCtSlot{}
	}
	switch x := syntax.Unparen(e).(type) {
	case *syntax.Name:
		if v, ok := f.info.Uses[x].(*Var); ok && logosCtPointer(v.Type()) {
			return nil, logosCtSlot{v: v}
		}
	case *syntax.Operation:
		if x.Op == syntax.And && x.Y == nil {
			return Typ[Bool], logosCtSlot{}
		}
	case *syntax.CallExpr:
		name, _ := syntax.Unparen(x.Fun).(*syntax.Name)
		if builtin, ok := f.info.Uses[name].(*Builtin); ok && builtin.id == _New {
			return Typ[Bool], logosCtSlot{}
		}
	}
	return nil, logosCtSlot{}
}

func (f *logosCtFlow) optionSource(dst *Option, e syntax.Expr) (Type, logosCtSlot) {
	if e == nil {
		return nil, logosCtSlot{}
	}
	switch x := syntax.Unparen(e).(type) {
	case *syntax.SelectorExpr:
		holder, field := f.directField(x)
		if field != nil {
			if src := logosAsOption(field.Type()); src != nil && Identical(src.Elem, dst.Elem) {
				return nil, logosCtSlot{v: holder, field: field.Id()}
			}
		}
	case *syntax.Name:
		switch v := f.info.Uses[x].(type) {
		case *Nil:
			return Typ[UntypedNil], logosCtSlot{}
		case *Var:
			if src := logosAsOption(v.Type()); src != nil {
				return logosCtOptionCopy(dst, v, src)
			}
			if Identical(v.Type(), dst.Elem) && logosCtCallbackStruct(v.Type()) != nil {
				return Typ[Bool], logosCtSlot{v: v}
			}
		}
	}
	return f.liftOption(dst, e)
}

func logosCtOptionCopy(dst *Option, v *Var, src *Option) (Type, logosCtSlot) {
	if Identical(src.Elem, dst.Elem) {
		return nil, logosCtSlot{v: v}
	}
	if Identical(v.Type(), dst.Elem) {
		return Typ[Bool], logosCtSlot{}
	}
	return nil, logosCtSlot{}
}

func (f *logosCtFlow) liftOption(dst *Option, e syntax.Expr) (Type, logosCtSlot) {
	typ := f.info.TypeOf(e)
	if typ == nil || !isValid(typ) {
		return nil, logosCtSlot{}
	}
	if _, tuple := typ.(*Tuple); tuple {
		return nil, logosCtSlot{}
	}
	if logosAsOption(typ) != nil && !Identical(typ, dst.Elem) {
		return nil, logosCtSlot{}
	}
	if logosCtPointer(dst.Elem) {
		return f.pointerSource(e)
	}
	return Typ[Bool], logosCtSlot{}
}

func (f *logosCtFlow) optionGuard(op *syntax.Operation) *Var {
	x, _ := syntax.Unparen(op.X).(*syntax.Name)
	y, _ := syntax.Unparen(op.Y).(*syntax.Name)
	if _, ok := f.info.Uses[x].(*Nil); ok {
		x, y = y, x
	}
	if _, ok := f.info.Uses[y].(*Nil); ok {
		if v := logosCtTrackedVar(f.info.Uses[x]); v != nil && logosAsOption(v.Type()) != nil {
			return v
		}
	}
	return nil
}

func (f *logosCtFlow) optionBranches(b *logosCtBlock, v *Var, present, absent *logosCtBlock) {
	for i, dst := range [2]*logosCtBlock{present, absent} {
		branch := new(logosCtBlock)
		b.next = append(b.next, logosCtFlowEdge{to: branch, guard: v, absent: i == 1})
		typ := Typ[Bool]
		if i == 1 {
			typ = Typ[UntypedNil]
		}
		branch.add(logosCtStep{writes: []logosCtWrite{{dst: v, logosCtFact: logosCtFact{typ: typ}, refine: true}}})
		branch.link(dst)
	}
}

func (f *logosCtFlow) optionPaths(b *logosCtBlock, e syntax.Expr, present, absent *logosCtBlock, field *Var) {
	name, _ := syntax.Unparen(e).(*syntax.Name)
	v, _ := f.info.Uses[name].(*Var)
	var slot string
	if field != nil {
		slot = field.Id()
	}
	b.next = append(b.next, logosCtFlowEdge{to: present, guard: v, field: slot}, logosCtFlowEdge{to: absent, guard: v, field: slot, absent: true})
}

func (e logosCtFlowEdge) enabled(values logosCtValues) bool {
	fact := values[e.guard]
	typ := fact.typ
	if e.field != "" && typ == Typ[Bool] {
		typ = fact.fields[e.field]
	}
	return typ == nil || (typ == Typ[UntypedNil]) == e.absent
}

func (f *logosCtFlow) callbackPointerMethod(expr *syntax.SelectorExpr) bool {
	sel := f.info.Selections[expr]
	if sel == nil || sel.Kind() != MethodVal || len(sel.Index()) != 1 || sel.Indirect() {
		return false
	}
	return sel.Obj().(*Func).hasPtrRecv() && logosCtCallbackStruct(sel.Recv()) != nil
}

func (f *logosCtFlow) optionalCall(b *logosCtBlock, call *syntax.CallExpr, sel *syntax.OptSelectExpr, delayed syntax.Expr) (*logosCtBlock, *logosCtBlock) {
	b = f.eval(b, call.Fun)
	args, join := new(logosCtBlock), new(logosCtBlock)
	var callback *Var
	if field, ok := f.info.Uses[sel.Sel].(*Var); ok && logosAsOption(field.Type()) != nil {
		callback = field
	}
	f.optionPaths(b, sel.X, args, join, callback)
	for _, arg := range call.ArgList {
		args = f.eval(args, arg)
	}
	if call != delayed && f.callbackPointerMethod((*syntax.SelectorExpr)(sel)) {
		name, _ := syntax.Unparen(sel.X).(*syntax.Name)
		if holder := logosCtTrackedVar(f.info.Uses[name]); holder != nil {
			args.add(logosCtStep{mutatedHolder: holder})
		}
	}
	return args, join
}

func (f *logosCtFlow) unevaluatedCall(call *syntax.CallExpr) bool {
	var name *syntax.Name
	switch fun := syntax.Unparen(call.Fun).(type) {
	case *syntax.Name:
		name = fun
	case *syntax.SelectorExpr:
		name = fun.Sel
	default:
		return false
	}
	builtin, ok := f.info.Uses[name].(*Builtin)
	if !ok {
		return false
	}
	switch builtin.id {
	case _Sizeof, _Alignof, _Offsetof:
		return true
	case _Len, _Cap:
		return f.constant(call) != nil
	}
	return false
}
