// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package logos

import (
	"bytes"
	"cmp"
	"fmt"
	"go/token"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"cmd/compile/internal/base"
	"cmd/compile/internal/syntax"
	"cmd/compile/internal/types2"
	"cmd/internal/logos/ejectpath"
	"cmd/internal/logosowned"
)

// ctCallArgsEnd returns the offset just past the argument list whose
// opening paren follows funEnd. A call's EndPos stops at the last
// argument (or the callee for an empty list), so the closing paren is
// found by scanning forward for the balanced close.
func ctCallArgsEnd(ctx cfCtx, funEnd int) int {
	end := funEnd
	depth := 0
	scanSegment(ctx.buf.b, funEnd, len(ctx.buf.b), func(t tok) bool {
		if t.comment {
			return true
		}
		switch t.kind {
		case token.LPAREN:
			depth++
		case token.RPAREN:
			depth--
			if depth == 0 {
				end = t.end
				return false
			}
		}
		return true
	})
	return end
}

// ctEjectInfix joins a comptime generic's name and the suffix that tells
// its instances apart in ejected source (see ctEjectNames).
const ctEjectInfix = "_logosct"

// ctEjectBlanked marks, by declaration identity, the imports blanked in
// ejected text. Surviving bindings of the same path stay reserved.
var ctEjectBlanked map[*syntax.ImportDecl]bool

// ctEjectNames names every comptime instance of the compiled package for
// logos eject. An instance printed in its defining package (owners) is
// <origin>_logosct_<h>, h the first 12 hex digits of its instance ID, so
// every package that needs it spells the same name. Any other instance is
// <origin>_logosct<N>, where N counts the instances of one origin name that
// the package prints, in package path and instance id order.
func ctEjectNames(origins map[string]*types2.Func, owners map[string]*types2.Package) map[string]string {
	ids := slices.Collect(maps.Keys(origins))
	slices.SortFunc(ids, func(a, b string) int {
		oa, ob := origins[a], origins[b]
		return cmp.Or(cmp.Compare(oa.Name(), ob.Name()), cmp.Compare(oa.Pkg().Path(), ob.Pkg().Path()), cmp.Compare(a, b))
	})
	names := make(map[string]string, len(ids))
	seq := make(map[string]int)
	for _, id := range ids {
		origin := origins[id].Name()
		if owners[id] != nil {
			names[id] = origin + ctEjectInfix + "_" + id[:min(len(id), 12)]
			continue
		}
		names[id] = origin + ctEjectInfix + strconv.Itoa(seq[origin])
		seq[origin]++
	}
	return names
}

func (p *packageLower) ctEjectNames() map[string]string {
	if p.ejectNames == nil {
		recs := ctEjectRecords(p.info)
		p.ejectOwners = ctEjectOwners(recs)
		p.ejectNames = ctEjectNames(ctEjectOrigins(recs), p.ejectOwners)
	}
	return p.ejectNames
}

// ctEjectRecords returns the comptime instances of the package by instance
// ID. The checked record wins over the prepared one, so the call-site
// renames, made before preparation, and the printed instances decide names
// and owners from the same records.
func ctEjectRecords(info *types2.Info) map[string]*types2.LogosCtInst {
	recs := make(map[string]*types2.LogosCtInst, len(info.LogosCtInst)+len(info.LogosCtPrepared))
	for _, rec := range info.LogosCtPrepared {
		recs[rec.ID] = rec
	}
	for _, rec := range info.LogosCtInst {
		recs[rec.ID] = rec
	}
	return recs
}

func ctEjectOrigins(recs map[string]*types2.LogosCtInst) map[string]*types2.Func {
	origins := make(map[string]*types2.Func, len(recs))
	for id, rec := range recs {
		origins[id] = rec.Origin
	}
	return origins
}

// ctEjectOwners returns, by instance ID, the defining package of every
// instance that logos eject prints once, in that package: the package can
// be imported, lies outside the standard library, and can name every type
// argument, and every instance the instance calls is printed the same way.
// The rule reads only the instance and the defining package's imports, so
// every package that needs the instance decides it the same way.
func ctEjectOwners(recs map[string]*types2.LogosCtInst) map[string]*types2.Package {
	owners := make(map[string]*types2.Package)
	for id, rec := range recs {
		if ctEjectOwnable(rec) {
			owners[id] = rec.Origin.Pkg()
		}
	}
	for changed := true; changed; {
		changed = false
		for id := range owners {
			for _, child := range ctEjectChildren(recs[id], recs) {
				if owners[child] == nil {
					delete(owners, id)
					changed = true
					break
				}
			}
		}
	}
	return owners
}

// ctEjectOwnable reports whether the defining package of rec can hold its
// ejected text: package main and external test packages cannot be
// imported, and any other package can hold it only when the first
// element of its path has a dot.
func ctEjectOwnable(rec *types2.LogosCtInst) bool {
	owner := rec.Origin.Pkg()
	if owner == nil || owner.Name() == "main" || strings.HasSuffix(owner.Path(), "_test") {
		return false
	}
	first, _, _ := strings.Cut(owner.Path(), "/")
	if !strings.Contains(first, ".") {
		return false
	}
	imported := map[string]bool{owner.Path(): true}
	for _, imp := range owner.Imports() {
		imported[imp.Path()] = true
	}
	for _, targ := range rec.Targs {
		if !ctEjectNameable(targ, owner, imported) {
			return false
		}
	}
	return true
}

func ctEjectWritable(owner *types2.Package) bool {
	if owner == nil || owner.Name() == "main" || strings.HasSuffix(owner.Path(), "_test") {
		return false
	}
	if _, ok := ejectpath.SupportRelPath(owner.Path()); ok {
		return true
	}
	first, _, _ := strings.Cut(owner.Path(), "/")
	return strings.Contains(first, ".")
}

// ctEjectNameable reports whether package owner can spell t: each named
// type in t is a package-level type of owner or an exported type of a
// package owner imports, and each field or method of a type literal in t
// is exported or belongs to owner.
func ctEjectNameable(t types2.Type, owner *types2.Package, imported map[string]bool) bool {
	member := func(obj types2.Object) bool {
		return obj.Exported() || obj.Pkg() != nil && obj.Pkg().Path() == owner.Path()
	}
	typeName := func(obj *types2.TypeName, targs *types2.TypeList) bool {
		if pkg := obj.Pkg(); pkg != nil {
			if pkg.Scope().Lookup(obj.Name()) != obj || pkg.Path() != owner.Path() && (!obj.Exported() || !imported[pkg.Path()]) {
				return false
			}
		}
		for i := range targs.Len() {
			if !ctEjectNameable(targs.At(i), owner, imported) {
				return false
			}
		}
		return true
	}
	vars := func(tuple *types2.Tuple) bool {
		for i := range tuple.Len() {
			if !ctEjectNameable(tuple.At(i).Type(), owner, imported) {
				return false
			}
		}
		return true
	}
	switch t := t.(type) {
	case *types2.Basic:
		return true
	case *types2.Named:
		return typeName(t.Obj(), t.TypeArgs())
	case *types2.Alias:
		return typeName(t.Obj(), t.TypeArgs())
	case *types2.Pointer:
		return ctEjectNameable(t.Elem(), owner, imported)
	case *types2.Slice:
		return ctEjectNameable(t.Elem(), owner, imported)
	case *types2.Array:
		return ctEjectNameable(t.Elem(), owner, imported)
	case *types2.Chan:
		return ctEjectNameable(t.Elem(), owner, imported)
	case *types2.Map:
		return ctEjectNameable(t.Key(), owner, imported) && ctEjectNameable(t.Elem(), owner, imported)
	case *types2.Signature:
		return vars(t.Params()) && vars(t.Results())
	case *types2.Struct:
		for i := range t.NumFields() {
			if f := t.Field(i); !member(f) || !ctEjectNameable(f.Type(), owner, imported) {
				return false
			}
		}
		return true
	case *types2.Interface:
		for i := range t.NumExplicitMethods() {
			if m := t.ExplicitMethod(i); !member(m) || !ctEjectNameable(m.Type(), owner, imported) {
				return false
			}
		}
		for i := range t.NumEmbeddeds() {
			if !ctEjectNameable(t.EmbeddedType(i), owner, imported) {
				return false
			}
		}
		return true
	}
	return false
}

// ejectCtSites renames, in the ejected text only, every call site of a
// comptime instance in the file to the instance's ejected name. The
// syntax tree keeps the site, so the native build is unchanged.
func (fl *fileLower) ejectCtSites() {
	fl.ejectCtSitesIn(fl.file)
}

// Apply the same dispatcher to the file and to checked const-for copies.
// A package selector names a function. Method selections instead need the
// receiver argument and must not also take the function-only rename.
func (fl *fileLower) ejectCtSitesIn(root syntax.Node) {
	info := fl.pkg.info
	if len(info.LogosCtSiteKeys) == 0 {
		return
	}
	parents := cfParents(root)
	var sites []*ctMethodSite
	syntax.Inspect(root, func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.Name:
			if info.LogosCtSiteKeys[n] == "" {
				return true
			}
			if sel, ok := parents[n].(*syntax.SelectorExpr); ok && sel.Sel == n && info.Selections[sel] != nil {
				return true
			}
			if sel, ok := parents[n].(*syntax.OptSelectExpr); ok && sel.Sel == n && ctOptionalCallee(sel, parents) {
				return true
			}
			fl.ejectCtSite(n, parents)
		case *syntax.CallExpr:
			if mc, ok := ctMethodCalleeOf(info, n); ok && mc.id != "" {
				sites = append(sites, fl.ctEjectMethodSite(n, mc))
			}
		}
		return true
	})
	if len(sites) != 0 {
		fl.ejectCtMethodSites(sites, parents)
	}
}

func ctOptionalCallee(sel *syntax.OptSelectExpr, parents map[syntax.Node]syntax.Node) bool {
	for node := syntax.Node(sel); ; node = parents[node] {
		switch parent := parents[node].(type) {
		case *syntax.ParenExpr:
		case *syntax.IndexExpr:
			if parent.X != node {
				return false
			}
		case *syntax.CallExpr:
			return parent.Fun == node
		default:
			return false
		}
	}
}

// ctInstByID returns the pre-check instance record with the given ID.
func ctInstByID(info *types2.Info, id string) *types2.LogosCtInst {
	for _, rec := range info.LogosCtInst {
		if rec.ID == id {
			return rec
		}
	}
	return nil
}

// ctMethodSite is one direct comptime-method call found by selector key.
type ctMethodSite struct {
	call       *syntax.CallExpr
	sel        *syntax.SelectorExpr
	targs      syntax.Expr
	id         string
	start, end int
	recv       span
	args       []span
	tuple      *ctTupleCall
	methodExpr bool
	group      bool
	place      ctTuplePlacement
	prefixes   ctTuplePrefixes
}

// Anchor the argument list at the checked call's opening paren, whether
// its method arguments were explicit, partly inferred, or absent.
func (fl *fileLower) ctEjectMethodSite(call *syntax.CallExpr, mc ctMethodCallee) *ctMethodSite {
	split, ok := splitCall(fl.src, fl.off(call.Pos()))
	if !ok || mc.methodExpr && len(split.args) == 0 {
		base.Fatalf("logos: cannot locate operands of method call at %s", call.Pos().String())
	}
	site := &ctMethodSite{call: call, sel: mc.sel, id: mc.id, methodExpr: mc.methodExpr, start: fl.exprStart(call), end: split.end}
	if idx, ok := syntax.Unparen(call.Fun).(*syntax.IndexExpr); ok {
		site.targs = idx.Index
	}
	if mc.methodExpr {
		site.recv = split.args[0]
	} else {
		site.recv = fl.ctMethodRecvSpan(call, mc)
	}
	if tuple, ok := ctTupleSiteOf(fl.pkg.info, call); ok {
		site.tuple = tuple
		if len(split.args) != len(call.ArgList) {
			base.Fatalf("logos: cannot split the operands of method call at %s", call.Pos().String())
		}
		site.args = split.args
		if mc.methodExpr {
			site.args = site.args[1:]
		}
	}
	return site
}

func (fl *fileLower) ejectCtMethodSites(sites []*ctMethodSite, parents map[syntax.Node]syntax.Node) {
	ctx := cfCtx{buf: fl.srcMap, starts: fl.start}
	fl.placeEjectTuples(sites, parents)
	slices.SortFunc(sites, func(a, b *ctMethodSite) int { return cmp.Compare(a.end, b.end) })
	for _, s := range sites {
		if s.methodExpr {
			fl.markEjectSite(s.sel)
		} else {
			fl.markEjectSite(s.sel.Sel)
		}
		if s.targs != nil {
			fl.markEjectSite(s.targs)
		}
		// Element aliases in erased type arguments must not survive as
		// overlapping edits in an unrolled region. Keep the value receiver.
		erased := fl.off(s.sel.Pos())
		if s.methodExpr {
			erased = s.start
		}
		fl.dropInner(span{erased, fl.off(s.call.Pos())})
		if s.group {
			continue
		}
		if s.tuple != nil {
			fl.ejectTupleCall(s, ctx)
			continue
		}
		text, end := fl.ejectMethodText(s)
		fl.add(s.start, end, text)
	}
}

func (fl *fileLower) ejectMethodScope(pos syntax.Pos) (*types2.Scope, syntax.Pos) {
	for r := fl.regionFor(pos); r != nil; r = fl.regionFor(pos) {
		for _, block := range r.blocks {
			scope := fl.pkg.info.Scopes[block]
			if scope == nil {
				continue
			}
			if inner := scope.Innermost(pos); inner != nil {
				return inner, pos
			}
		}
		pos = r.owner
	}
	return fl.sortedScopeAt(pos), pos
}

// ejectInstanceName spells the ejected name of instance id in this file.
// An instance printed in another package takes that package's qualifier.
func (fl *fileLower) ejectInstanceName(id string, pos syntax.Pos) string {
	eject := fl.pkg.ctEjectNames()[id]
	if owner := fl.pkg.ejectOwners[id]; owner != nil && owner.Path() != fl.pkg.tpkg.Path() {
		identity := cmp.Or(base.LogosEjectImportPath, fl.pkg.tpkg.Path())
		if base.LogosEject != "" && !ctImportAllowed(fl.pkg.tpkg, identity, owner) {
			fl.cfError(pos, "[portability::eject_import_visibility] comptime method call cannot import package %s from %s", owner.Path(), ctEjectVisibleFrom(identity))
			return eject
		}
		if q := fl.ensureEjectImport(owner.Path(), pos); q != "" {
			scope, at := fl.ejectMethodScope(pos)
			return fl.unshadowedQualifier(owner, q, scope, at) + "." + eject
		}
	}
	return eject
}

// Rewrite only the call head and receiver. The original arguments stay
// available to later passes, including interpolation. Moving the receiver
// as a live copy preserves edits and origin chunks inside it as well.
func (fl *fileLower) ejectMethodText(s *ctMethodSite) (string, int) {
	eject := fl.ejectInstanceName(s.id, s.call.Pos())
	recvExpr := s.sel.X
	if s.methodExpr {
		recvExpr = s.call.ArgList[0]
	}
	recv, _ := fl.ejectMethodRecv(s, fl.copyRegion(s.recv), fl.pkg.info.TypeOf(recvExpr), false)
	head := eject + "(" + recv
	if s.start < s.recv.start {
		head = keepComments(fl.src, s.start, s.recv.start, head)
	}
	if s.methodExpr {
		return head, s.recv.end
	}
	open := fl.off(s.call.Pos()) + 1
	if bytes.IndexByte(fl.src[s.recv.end:open], '/') >= 0 {
		head = keepComments(fl.src, s.recv.end, open, head)
	}
	if len(s.call.ArgList) != 0 || bytes.IndexByte(fl.src[open:s.end], '\n') >= 0 {
		head += ", "
	}
	return head, open
}

func (fl *fileLower) ejectTupleRecv(s *ctMethodSite, recvOperand string, recvTyp types2.Type) (recvT, bindRecv, callRecv string) {
	info := fl.pkg.info
	recvT = fl.cswName("mtuprecv")
	bindRecv = recvOperand
	projTyp := recvTyp
	if s.tuple.recvAddr {
		bindRecv = "&" + recvOperand
		projTyp = types2.NewPointer(recvTyp)
	}
	callRecv, callTyp := fl.ejectMethodRecvProject(s, recvT, projTyp, false)
	if rec := ctInstByID(info, s.id); rec != nil && rec.Sig != nil && rec.Sig.Params().Len() > 0 && callTyp != nil {
		switch ctMethodRecvAdjust(rec.Sig.Params().At(0).Type(), callTyp) {
		case 1:
			callRecv = "&" + callRecv
		case -1:
			callRecv = "*" + callRecv
		}
	}
	return recvT, bindRecv, callRecv
}

// ejectMethodRecvProject applies promotion projection to rendered receiver
// text, returning the text and the projected type without the
// value/pointer adjustment. Tuple ejection binds the unprojected receiver
// before the tuple and projects the bound temporary at the call.
func (fl *fileLower) ejectMethodRecvProject(s *ctMethodSite, recv string, recvTyp types2.Type, projected bool) (string, types2.Type) {
	if projected {
		return recv, recvTyp
	}
	rec := ctInstByID(fl.pkg.info, s.id)
	if rec == nil {
		return recv, recvTyp
	}
	fields, eff, ok := ctGroupRecvFields(recvTyp, s.sel, fl.pkg.info, rec.Origin)
	if !ok {
		return recv, recvTyp
	}
	return recv + fl.ejectMethodPath(s.sel, fields), eff
}

func (fl *fileLower) ejectMethodPath(sel *syntax.SelectorExpr, fields []*types2.Var) string {
	var path strings.Builder
	for _, field := range fields {
		if base.LogosEject != "" && !field.Exported() && field.Pkg().Path() != fl.pkg.tpkg.Path() {
			fl.cfError(sel.Sel.Pos(), "[comptime::unexported_in_exported] promoted comptime method %s requires unexported field %s of package %s", sel.Sel.Value, field.Name(), field.Pkg().Path())
			return ""
		}
		path.WriteByte('.')
		path.WriteString(field.Name())
	}
	return path.String()
}

// ejectMethodRecv applies promotion projection and receiver adjustment to
// rendered receiver text, returning the text and the adjusted type. A
// group capture that already bound the embedded receiver passes projected
// to skip the projection; only the receiver adjustment still applies.
func (fl *fileLower) ejectMethodRecv(s *ctMethodSite, recv string, recvTyp types2.Type, projected bool) (string, types2.Type) {
	info := fl.pkg.info
	recv, recvTyp = fl.ejectMethodRecvProject(s, recv, recvTyp, projected)
	if rec := ctInstByID(info, s.id); rec != nil && rec.Sig != nil && rec.Sig.Params().Len() > 0 {
		if got := recvTyp; got != nil {
			switch ctMethodRecvAdjust(rec.Sig.Params().At(0).Type(), got) {
			case 1:
				recv = "&" + recv
			case -1:
				recv = "*" + recv
			}
		}
	}
	return recv, recvTyp
}

func (fl *fileLower) ejectTupleCall(s *ctMethodSite, ctx cfCtx) {
	decls, text := fl.ejectTupleOperands(s)
	p := s.place
	switch {
	case p.before != nil:
		*p.before += decls
	case p.block != nil:
		stmt := *p.block
		start := cfStmtStart(ctx, stmt)
		end := fl.hoistedStmtEnd(stmt)
		fl.add(start, start, "{ "+decls)
		fl.add(end, end, " }")
	case p.list != nil:
		start := cfStmtStart(ctx, (*p.list)[p.index])
		fl.add(start, start, decls)
	default:
		results := fl.ejectTupleResults(s)
		if results != "" {
			text = "return " + text
		}
		text = "func()" + results + " { " + decls + text + " }()"
	}
	fl.add(s.start, s.end, text)
}

func (fl *fileLower) ejectTupleOperands(s *ctMethodSite) (string, string) {
	t := s.tuple
	var decls, call strings.Builder
	for _, outer := range slices.Backward(s.place.callbacksInsideOut) {
		fun := syntax.Unparen(outer.Fun)
		r := span{fl.off(syntax.StartPos(fun)), fl.off(syntax.EndPos(fun))}
		name := fl.cswName("mtupfun")
		decls.WriteString(name)
		decls.WriteString(" := ")
		decls.WriteString(fl.moveRegion(r, name))
		decls.WriteString("; ")
	}
	recvT, bindRecv, callRecv := fl.ejectTupleRecv(s, fl.copyRegion(s.recv), fl.pkg.info.TypeOf(t.recv))
	next := s.start
	bind := func(slot int, r span, names, rhs string) {
		decls.WriteString(s.prefixes.at(slot))
		if bytes.IndexByte(fl.src[next:r.start], '/') >= 0 {
			names = keepComments(fl.src, next, r.start, names)
		}
		decls.WriteString(names)
		decls.WriteString(" := ")
		decls.WriteString(rhs)
		decls.WriteString("; ")
		next = r.end
	}
	bind(0, s.recv, recvT, bindRecv)
	call.WriteString(fl.ejectInstanceName(s.id, s.call.Pos()))
	call.WriteByte('(')
	call.WriteString(callRecv)
	for i := range t.pre {
		name := fl.cswName("mtup")
		bind(i+1, s.args[i], name, fl.copyRegion(s.args[i]))
		call.WriteString(", ")
		call.WriteString(name)
	}
	call.WriteString(", ")
	results := call.Len()
	for i := range t.arity {
		if i != 0 {
			call.WriteString(", ")
		}
		call.WriteString(fl.cswName("mtup"))
	}
	r := s.args[len(t.pre)]
	bind(len(t.pre)+1, r, call.String()[results:], fl.copyRegion(r))
	call.WriteByte(')')
	return decls.String(), keepComments(fl.src, next, s.end, call.String())
}

func (fl *fileLower) ejectTupleResults(s *ctMethodSite) string {
	rec := ctInstByID(fl.pkg.info, s.id)
	if rec == nil || rec.Sig == nil {
		base.Fatalf("logos: missing tuple method signature at %s", s.call.Pos().String())
	}
	results := rec.Sig.Results()
	if results.Len() == 0 {
		return ""
	}
	pos := s.call.Pos()
	names := make([]string, results.Len())
	for i := range names {
		t := results.At(i).Type()
		_, text, ok := fl.ctTupleResultSpelling(pos, t, rec.Origin)
		if !ok {
			fl.cfError(pos, "[comptime::unexported_in_exported] cannot name result %s of comptime method %s", t, s.sel.Sel.Value)
			return ""
		}
		names[i] = text
	}
	return " (" + strings.Join(names, ", ") + ")"
}

func (fl *fileLower) ejectMethodOperand(e syntax.Expr, ctx cfCtx) string {
	start, end := fl.off(syntax.StartPos(e)), cfExactEnd(ctx, e)
	// A call operand ends at its closing parenthesis, which
	// syntax.EndPos does not reach: it stops at the last argument,
	// at the function for an empty call, and inside the wrapper
	// for a parenthesized call. Extend past the balanced close
	// paren found from the callee, keeping whichever end is wider.
	if call, ok := syntax.Unparen(e).(*syntax.CallExpr); ok {
		if callEnd := ctCallArgsEnd(ctx, cfExactEnd(ctx, call.Fun)); callEnd > end {
			end = callEnd
		}
	}
	return fl.copyRegion(span{start, end})
}

// markEjectSite records one node whose text vanishes in ejected output.
func (fl *fileLower) markEjectSite(n syntax.Node) {
	if fl.ejectSites == nil {
		fl.ejectSites = make(map[syntax.Node]bool)
	}
	fl.ejectSites[n] = true
}

// ejectCtSite renames one keyed site, with its type arguments, to the
// ejected name of its instance in the ejected text. The site loses its
// qualifier unless the instance is printed in its defining package.
func (fl *fileLower) ejectCtSite(name *syntax.Name, parents map[syntax.Node]syntax.Node) {
	id := fl.pkg.info.LogosCtSiteKeys[name]
	eject, ok := fl.pkg.ctEjectNames()[id]
	if !ok {
		return
	}
	owned := fl.pkg.ejectOwners[id] != nil
	var site syntax.Expr = name
	replaced := []syntax.Node{name}
	if sel, ok := parents[site].(*syntax.SelectorExpr); ok && sel.Sel == name {
		site = sel
		if !owned {
			replaced = []syntax.Node{sel}
		}
	}
	if index, ok := parents[site].(*syntax.IndexExpr); ok && index.X == site {
		site = index
		if owned {
			replaced = append(replaced, index.Index)
		} else {
			replaced = []syntax.Node{index}
		}
	}
	ctx := cfCtx{buf: fl.srcMap, starts: fl.start}
	erased := span{offAt(fl.start, syntax.StartPos(replaced[0])), cfExactEnd(ctx, site)}
	fl.dropInner(erased)
	fl.add(erased.start, erased.end, eject)
	if fl.ejectSites == nil {
		fl.ejectSites = make(map[syntax.Node]bool)
	}
	for _, n := range replaced {
		fl.ejectSites[n] = true
	}
	fl.changed = true
}

// ejectBlankImport blanks, in the ejected text only, an import that only
// renamed call sites used.
func (fl *fileLower) ejectBlankImport(imp *syntax.ImportDecl) {
	if ctEjectRetained[imp] != nil {
		return
	}
	path, _ := strconv.Unquote(imp.Path.Value)
	local, ok := fl.cfImportLocalName(imp)
	if qualifier, owned := ownedEjectImports[fl.file][path]; owned && ok && qualifier == local {
		return
	}
	fl.cfBlankImportText(imp)
	hideEjectImport(imp)
	fl.changed = true
}

func hideEjectImport(imp *syntax.ImportDecl) {
	if base.LogosEject == "" {
		return
	}
	if ctEjectBlanked == nil {
		ctEjectBlanked = make(map[*syntax.ImportDecl]bool)
	}
	ctEjectBlanked[imp] = true
}

// EjectCtInstances appends to edits the ejected source of every checked
// comptime instance of the package. An instance whose defining package can
// hold it (ctEjectOwners) is printed once, in a generated file of that
// package, through the owned-request transport. Other instances retain the
// call site's build constraints in a separate file if imports hide
// predeclared names.
// An inaccessible function can use an exported bridge in the defining package.
func EjectCtInstances(pkg *types2.Package, info *types2.Info, files []*syntax.File, src map[*syntax.File][]byte, edits map[*syntax.File][]Edit) error {
	recs := ctEjectRecords(info)
	owners := ctEjectOwners(recs)
	names := ctEjectNames(ctEjectOrigins(recs), owners)
	byID := make(map[string]*types2.LogosCtInst, len(info.LogosCtPrepared))
	for _, rec := range info.LogosCtPrepared {
		byID[rec.ID] = rec
	}
	sites := ctEjectTraceSites(files)
	order := make([]*syntax.File, 0, len(files))
	for _, file := range files {
		if _, ok := src[file]; ok {
			order = append(order, file)
		}
	}
	if len(order) == 0 {
		return nil
	}
	if len(info.LogosCtInitWitnesses) != 0 {
		if err := ejectCtInitEdges(info, order, src, edits); err != nil {
			return err
		}
	}
	slices.SortStableFunc(order, func(a, b *syntax.File) int {
		return cmp.Compare(ctEjectTestRank(a), ctEjectTestRank(b))
	})
	placed, owned := ctEjectPlace(order, info, byID, owners)
	for i, file := range order {
		if len(placed[i]) == 0 {
			continue
		}
		p := newCtEjectPrinter(pkg, info, file, names, owners)
		p.sites = sites
		p.records = byID
		for _, id := range placed[i] {
			if err := p.instance(byID[id]); err != nil {
				return err
			}
		}
		if p.file == nil {
			if err := ctEjectLocalFile(pkg, file, p.text.String()); err != nil {
				return err
			}
			continue
		}
		edits[file] = append(edits[file], p.edits(src[file])...)
	}
	for _, id := range owned {
		if err := ctEjectOwned(byID[id], names, owners, sites, byID); err != nil {
			return err
		}
	}
	return nil
}

// ctEjectOwned prints rec in its defining package as one generated file,
// requested through the owned-request transport. The text depends only on
// the instance, so the requests of every package that needs it carry the
// same source and merge into one file.
func ctEjectOwned(rec *types2.LogosCtInst, names map[string]string, owners map[string]*types2.Package, sites map[string]*syntax.VarDecl, records map[string]*types2.LogosCtInst) error {
	owner := rec.Origin.Pkg()
	p := &ctEjectPrinter{consumer: owner, importPath: owner.Path(), names: names, owners: owners, records: records, taken: make(map[string]bool), sites: sites}
	if err := p.instance(rec); err != nil {
		return err
	}
	decls, ok := ownedDeclsForTypes(rec.Targs...)
	if !ok {
		decls = []logosowned.Declaration{}
	}
	if fb := rec.Origin.Pos().FileBase(); fb != nil {
		if file := ownedDeclBasename(fb.Filename()); file != "" && file != "." && file != ".." {
			decls = append(decls, logosowned.Declaration{Owner: owner.Path(), File: file})
		}
	}
	if !emitOwnedSource(owner.Path(), owner.Name(), "", "package "+owner.Name()+"\n"+p.text.String()+"\n", decls) {
		return fmt.Errorf("ejected comptime instance %s has no package clause", names[rec.ID])
	}
	return nil
}

func ctEjectTestRank(file *syntax.File) int {
	name := file.Pos().FileBase().Filename()
	if strings.HasSuffix(name, "_test.lgo") || strings.HasSuffix(name, "_test.go") {
		return 1
	}
	return 0
}

func ctEjectLocalFile(pkg *types2.Package, file *syntax.File, text string) error {
	path := cmp.Or(base.LogosEjectImportPath, pkg.Path())
	decl := logosowned.Declaration{Owner: path, File: ownedDeclBasename(file.Pos().FileBase().Filename())}
	if !emitOwnedSource(path, pkg.Name(), "", "package "+pkg.Name()+"\n"+text+"\n", []logosowned.Declaration{decl}) {
		return fmt.Errorf("cannot emit declarations for %s", path)
	}
	return nil
}

func ctEjectBuiltinAlias(consumer *types2.Package, from string, origin *types2.Func, obj *types2.TypeName) (string, error) {
	owner := origin.Pkg()
	if !ctEjectWritable(owner) || !ctImportAllowed(consumer, from, owner) || !hasLogosFacts(owner) || !ctTupleBinds(owner.Scope(), syntax.Pos{}, obj) {
		return "", &CtEjectRefusal{origin.Pos(), fmt.Sprintf("[portability::eject_import_visibility] cannot name predeclared type %s in package %s for %s", obj.Name(), ctEjectVisibleFrom(from), origin.FullName())}
	}
	name := "Logos_Builtin_" + obj.Name()
	source := "package " + owner.Name() + "\ntype " + name + " = " + obj.Name() + "\n"
	decl := logosowned.Declaration{Owner: owner.Path(), File: ownedDeclBasename(origin.Pos().FileBase().Filename())}
	if !emitOwnedSource(owner.Path(), owner.Name(), "", source, []logosowned.Declaration{decl}) {
		return "", fmt.Errorf("cannot emit predeclared type %s in %s", obj.Name(), owner.Path())
	}
	return name, nil
}

func ctEjectImportName(imp *syntax.ImportDecl, info *types2.Info) *types2.PkgName {
	if ctEjectBlanked[imp] {
		return nil
	}
	if pn := ctEjectRetained[imp]; pn != nil {
		return pn
	}
	return info.PkgNameOf(imp)
}

// ctEjectPlace returns, per file of order, the instances reached from its
// call sites in breadth-first order and the
// instances printed in their defining package.
func ctEjectPlace(order []*syntax.File, info *types2.Info, byID map[string]*types2.LogosCtInst, owners map[string]*types2.Package) ([][]string, []string) {
	keys := info.LogosCtSiteKeys
	rank := make(map[*syntax.PosBase]int, len(order))
	for i, f := range order {
		rank[f.Pos().FileBase()] = i
	}
	roots := make(map[int][]*syntax.Name)
	for name, id := range keys {
		if byID[id] == nil {
			continue
		}
		if i, ok := rank[name.Pos().FileBase()]; ok {
			roots[i] = append(roots[i], name)
		}
	}
	seen := make(map[string]bool)
	placed := make([][]string, len(order))
	var owned []string
	for i := range order {
		sites := roots[i]
		slices.SortFunc(sites, func(a, b *syntax.Name) int { return a.Pos().Cmp(b.Pos()) })
		queue := make([]string, 0, len(sites))
		for _, site := range sites {
			queue = append(queue, keys[site])
		}
		for len(queue) != 0 {
			id := queue[0]
			queue = queue[1:]
			if seen[id] {
				continue
			}
			seen[id] = true
			if owners[id] != nil {
				owned = append(owned, id)
			} else {
				placed[i] = append(placed[i], id)
			}
			queue = append(queue, ctEjectChildren(byID[id], byID)...)
		}
	}
	return placed, owned
}

func ctEjectChildren(rec *types2.LogosCtInst, byID map[string]*types2.LogosCtInst) []string {
	var ids []string
	visit := func(n syntax.Node) bool {
		if name, ok := n.(*syntax.Name); ok {
			if id := rec.Info.LogosCtSiteKeys[name]; byID[id] != nil {
				ids = append(ids, id)
			}
		}
		return true
	}
	syntax.Inspect(rec.Decl, visit)
	for _, helper := range rec.Helpers {
		syntax.Inspect(helper, visit)
	}
	return ids
}

// ctEjectPrinter prints instances into one file of the consumer package,
// or, with no file, into a generated file of the defining package
// (consumer), where every other package is named through its owner
// import qualifier.
type ctEjectPrinter struct {
	consumer    *types2.Package
	file        *syntax.File
	names       map[string]string
	owners      map[string]*types2.Package
	records     map[string]*types2.LogosCtInst
	imports     map[string][]string
	taken       map[string]bool
	locals      map[string]bool
	caseAliases *unionCaseAliases
	caseRoots   []syntax.Node
	boxed       map[types2.Object]bool
	added       []ctEjectImport
	text        strings.Builder

	sites         map[string]*syntax.VarDecl
	own           string
	siteNames     map[*types2.Var]string
	siteText      []string
	importPath    string
	origin        *types2.Func
	visibilityErr error
}

type ctEjectImport struct {
	name, path string
}

func newCtEjectPrinter(consumer *types2.Package, info *types2.Info, file *syntax.File, names map[string]string, owners map[string]*types2.Package) *ctEjectPrinter {
	p := &ctEjectPrinter{consumer: consumer, file: file, names: names, owners: owners, imports: make(map[string][]string), taken: make(map[string]bool)}
	p.importPath = cmp.Or(base.LogosEjectImportPath, consumer.Path())
	for _, decl := range file.DeclList {
		imp, ok := decl.(*syntax.ImportDecl)
		if !ok || imp.Path == nil || imp.LocalPkgName != nil && imp.LocalPkgName.Value == ctTraceRT {
			continue
		}
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		pn := ctEjectImportName(imp, info)
		if pn == nil || pn.Name() == "_" || pn.Name() == "." {
			continue
		}
		if types2.Universe.Lookup(pn.Name()) != nil {
			p.file = nil
			return p
		}
		p.taken[pn.Name()] = true
		p.imports[path] = append(p.imports[path], pn.Name())
	}
	for _, qualifier := range ownedEjectImports[file] {
		p.taken[qualifier] = true
	}
	return p
}

func (p *ctEjectPrinter) alias(pkg *types2.Package) string {
	if !p.importAllowed(pkg) {
		p.rejectImport(p.origin.Pos(), pkg.Path())
		return pkg.Name()
	}
	if p.file == nil {
		return ownedOwnerImport(p.importPath, pkg.Path())
	}
	path := pkg.Path()
	for _, name := range p.imports[path] {
		if !p.locals[name] {
			return name
		}
	}
	name := pkg.Name()
	for i := 2; name == p.own || p.taken[name] || p.locals[name] || p.consumer.Scope().Lookup(name) != nil || types2.Universe.Lookup(name) != nil; i++ {
		name = pkg.Name() + strconv.Itoa(i)
	}
	p.taken[name] = true
	p.imports[path] = append(p.imports[path], name)
	p.added = append(p.added, ctEjectImport{name, path})
	return name
}

func (p *ctEjectPrinter) qualify(pkg *types2.Package) string {
	if pkg.Path() == p.consumer.Path() {
		return ""
	}
	return p.alias(pkg)
}

// typeText spells t in the printed text, where the types declared in the
// instance body are declared by their bare names.
func (p *ctEjectPrinter) typeText(t types2.Type) string {
	return types2.LogosEjectTypeString(t, p.qualify, func(obj types2.Object) {
		if pkg := obj.Pkg(); pkg != nil && pkg.Path() != p.consumer.Path() && !obj.Exported() && p.visibilityErr == nil {
			p.visibilityErr = p.unexported(p.origin.Pos(), obj.Name(), pkg.Path())
		}
	}, p.builtinTypeName)
}

func (p *ctEjectPrinter) builtinTypeName(obj *types2.TypeName) string {
	if obj.Parent() != types2.Universe || p.consumer.Scope().Lookup(obj.Name()) == nil || ctTupleBinds(p.consumer.Scope(), syntax.Pos{}, obj) {
		return ""
	}
	name, err := ctEjectBuiltinAlias(p.consumer, p.importPath, p.origin, obj)
	if err != nil {
		if p.visibilityErr == nil {
			p.visibilityErr = err
		}
		return ""
	}
	return p.alias(p.origin.Pkg()) + "." + name
}

// instName returns the ejected spelling of a call of instance id, or false
// when the package does not name that instance.
func (p *ctEjectPrinter) instName(id string) (string, bool) {
	name, ok := p.names[id]
	if !ok {
		return "", false
	}
	if owner := p.owners[id]; owner != nil {
		if child := p.records[id]; child != nil && !p.directReference(owner, child.Origin.Exported()) {
			if child.Origin.Signature().Recv() == nil {
				callee := ctEjectCallee{
					fn:           child.Origin,
					name:         name,
					sig:          child.Sig,
					instanceArgs: child.Targs,
				}
				if bridge := p.bridgeFunction(callee); bridge != "" {
					return bridge, true
				}
			}
			p.rejectImport(p.origin.Pos(), owner.Path())
		}
		if q := p.qualify(owner); q != "" {
			return q + "." + name, true
		}
	}
	return name, true
}

type ctEjectSlot struct {
	slot, old reflect.Value
}

var ctEjectExprType = reflect.TypeFor[syntax.Expr]()

// instance prints rec as plain Go under its ejected name. Every rename is
// a temporary change of the checked syntax, undone before it returns,
// because the native backend still compiles the same declarations.
func (p *ctEjectPrinter) instance(rec *types2.LogosCtInst) (err error) {
	facts := rec.Info
	own := p.names[rec.ID]
	p.own, p.siteNames, p.siteText = own, nil, nil
	p.origin, p.visibilityErr = rec.Origin, nil
	roots := make([]syntax.Node, 0, 1+len(rec.Helpers))
	roots = append(roots, rec.Decl)
	for _, helper := range rec.Helpers {
		roots = append(roots, helper)
	}
	type renamed struct {
		name *syntax.Name
		old  string
	}
	var slots []ctEjectSlot
	var values []renamed
	defer func() {
		for i := len(values) - 1; i >= 0; i-- {
			values[i].name.Value = values[i].old
		}
		for i := len(slots) - 1; i >= 0; i-- {
			slots[i].slot.Set(slots[i].old)
		}
	}()
	setValue := func(n *syntax.Name, value string) {
		if n.Value != value {
			values = append(values, renamed{n, n.Value})
			n.Value = value
		}
	}
	replace := func(slot reflect.Value) {
		e, _ := slot.Interface().(syntax.Expr)
		if e == nil {
			return
		}
		if id := ctEjectSiteID(e, facts); id != "" {
			if name, ok := p.instName(id); ok {
				slots = append(slots, ctEjectSlot{slot, reflect.ValueOf(slot.Interface())})
				slot.Set(reflect.ValueOf(syntax.NewName(e.Pos(), name)))
				return
			}
		}
		if capture, ok := capturedOptReceivers[e]; ok && capture.owner.Path() != p.consumer.Path() {
			slots = append(slots, ctEjectSlot{slot, reflect.ValueOf(e)})
			slot.Set(reflect.ValueOf(capture.call(e.Pos(), p.alias(capture.owner))))
			return
		}
		if sel, ok := e.(*syntax.SelectorExpr); ok {
			if bare, ok := p.selfBare(sel, facts); ok {
				slots = append(slots, ctEjectSlot{slot, reflect.ValueOf(slot.Interface())})
				slot.Set(reflect.ValueOf(bare))
				return
			}
		}
		if name := p.bridgeExpr(e, facts); name != "" {
			slots = append(slots, ctEjectSlot{slot, reflect.ValueOf(slot.Interface())})
			slot.Set(reflect.ValueOf(syntax.NewName(e.Pos(), name)))
		}
	}
	p.locals = ctEjectLocals(roots, facts)
	p.caseRoots = roots
	defer func() { p.locals, p.boxed, p.caseAliases, p.caseRoots = nil, nil, nil, nil }()
	renames := make(map[types2.Object]string)
	if obj := facts.Defs[rec.Decl.Name]; obj != nil {
		renames[obj] = own
	}
	for _, helper := range rec.Helpers {
		for _, name := range ctEjectDeclNames(helper) {
			if obj := facts.Defs[name]; obj != nil {
				renames[obj] = own + "_" + name.Value
			}
		}
	}
	for _, root := range roots {
		syntax.Inspect(root, func(n syntax.Node) bool {
			v := reflect.ValueOf(n)
			if v.Kind() != reflect.Pointer || v.Elem().Kind() != reflect.Struct {
				return true
			}
			v = v.Elem()
			for i := range v.NumField() {
				f := v.Field(i)
				switch {
				case !f.CanSet():
				case f.Type() == ctEjectExprType:
					replace(f)
				case f.Kind() == reflect.Slice && f.Type().Elem() == ctEjectExprType:
					for j := range f.Len() {
						replace(f.Index(j))
					}
				}
			}
			return true
		})
	}
	local, err := ctEjectPlanLocal(rec)
	if err != nil {
		return err
	}
	p.boxed = make(map[types2.Object]bool)
	for i, helper := range rec.Helpers {
		d, ok := helper.(*syntax.VarDecl)
		body, bound := local.bound[i]
		if !ok || !bound {
			continue
		}
		if owner := rec.Origin.Pkg(); owner.Path() != p.consumer.Path() {
			return &CtEjectRefusal{d.Pos(), fmt.Sprintf("[comptime::copied_instance_state] a comptime instance of %s ejected into package %s keeps a variable over %s, a type declared in its body; the native build holds it once per instance, but each package that prints the instance would hold its own", rec.Origin.FullName(), p.consumer.Path(), body.Name())}
		}
		p.boxed[facts.Defs[d.NameList[0]]] = true
	}
	sels := make(map[*syntax.Name]bool)
	for _, root := range roots {
		syntax.Inspect(root, func(n syntax.Node) bool {
			if err != nil {
				return false
			}
			switch n := n.(type) {
			case *syntax.SelectorExpr:
				sels[n.Sel] = true
			case *syntax.Name:
				var value string
				value, err = p.nameText(n, facts, renames, sels)
				setValue(n, value)
			}
			return true
		})
	}
	if err != nil {
		return err
	}
	setValue(rec.Decl.Name, own)
	boxes, restore, err := p.placeLocal(rec, local, renames)
	defer restore()
	if err != nil {
		return err
	}
	if p.visibilityErr != nil {
		return p.visibilityErr
	}
	if p.caseAliases != nil {
		restoreAliases := p.insertCtCaseAliases()
		defer restoreAliases()
	}
	restoreUnions := ctEjectRuntimeUnionDecls(roots, facts)
	defer restoreUnions()
	var b strings.Builder
	if _, err := syntax.Fprint(&b, rec.Decl, 0); err != nil {
		return err
	}
	for i, helper := range rec.Helpers {
		if _, bound := local.bound[i]; bound {
			continue
		}
		b.WriteString("\n\n")
		if fn, ok := helper.(*syntax.FuncDecl); ok {
			if params := facts.LogosCtEjectParams[fn]; params != nil {
				source := *fn
				source.TParamList = params
				helper = &source
			}
		}
		if _, err := syntax.Fprint(&b, ctEjectUngrouped(helper), 0); err != nil {
			return err
		}
	}
	for _, box := range boxes {
		b.WriteString("\n\n")
		b.WriteString(box)
	}
	for _, site := range p.siteText {
		b.WriteString("\n\n")
		b.WriteString(site)
	}
	text := b.String()
	if _, err := syntax.Parse(syntax.NewFileBase(own), strings.NewReader("package p\n\n"+text), nil, nil, 0); err != nil {
		return fmt.Errorf("ejected comptime instance %s is not Go: %v\n%s", own, err, text)
	}
	p.text.WriteString("\n\n")
	p.text.WriteString(text)
	return nil
}

// selfBare returns the bare selector when sel qualifies the consumer
// package, so an ejected instance never imports the package it is printed
// into. A caller-owned defaulted struct passed to an imported comptime
// generic keeps its package qualifier for native checking; printing that
// qualifier in the caller's own file would record a self-import and the
// ejected module would not build. The rewrite is skipped when the selector
// names another package, or when an instance local shadows the bare name.
// Generic type arguments stay on the enclosing index expression, which
// this rewrite does not touch.
func (p *ctEjectPrinter) selfBare(sel *syntax.SelectorExpr, facts *types2.Info) (*syntax.Name, bool) {
	qual, ok := sel.X.(*syntax.Name)
	if !ok {
		return nil, false
	}
	obj := facts.Uses[qual]
	if obj == nil {
		obj = facts.Defs[qual]
	}
	pn, ok := obj.(*types2.PkgName)
	if !ok || pn.Imported() == nil || pn.Imported().Path() != p.consumer.Path() {
		return nil, false
	}
	if target := facts.Uses[sel.Sel]; target != nil {
		if pkg := target.Pkg(); pkg != nil && pkg.Path() != p.consumer.Path() {
			return nil, false
		}
	}
	if p.locals[sel.Sel.Value] {
		return nil, false
	}
	return sel.Sel, true
}

func ctEjectSiteID(e syntax.Expr, facts *types2.Info) string {
	if index, ok := e.(*syntax.IndexExpr); ok {
		e = index.X
	}
	switch x := e.(type) {
	case *syntax.Name:
		return facts.LogosCtSiteKeys[x]
	case *syntax.SelectorExpr:
		return facts.LogosCtSiteKeys[x.Sel]
	}
	return ""
}

func (p *ctEjectPrinter) nameText(n *syntax.Name, facts *types2.Info, renames map[types2.Object]string, sels map[*syntax.Name]bool) (string, error) {
	if n.Value == "_logos_ct_type" || n.Value == ctCaseTypeName {
		typ := n.GetTypeInfo().Type
		if typ == nil {
			return "", fmt.Errorf("%s: comptime instance type without a checked type", n.Pos())
		}
		if n.Value == ctCaseTypeName {
			return p.caseTypeText(typ, facts), nil
		}
		return p.typeText(typ), nil
	}
	if ref, ok := facts.LogosCtConstMapUses[n]; ok {
		return p.constMapText(n, ref, facts.Uses[n])
	}
	obj := facts.Uses[n]
	if obj == nil {
		obj = facts.Defs[n]
	}
	if obj == nil {
		if n.Value == rtAlias {
			return p.alias(types2.NewPackage(rtImportPath, "rt")), nil
		}
		return n.Value, nil
	}
	if v, ok := obj.(*types2.Var); ok && v.Pkg() != nil && v.Parent() == v.Pkg().Scope() && p.sites[v.Name()] != nil {
		return p.siteName(v)
	}
	if c, ok := obj.(*types2.Const); ok && c.Pkg() == nil && c.Parent() == nil {
		return p.constText(c), nil
	}
	if name, ok := renames[obj]; ok {
		if args := facts.LogosCtEjectArgs[n]; len(args) != 0 {
			types := make([]string, len(args))
			for i, t := range args {
				types[i] = p.caseTypeText(t, facts)
			}
			return name + "[" + strings.Join(types, ", ") + "]", nil
		}
		if p.boxed[obj] {
			return "(*" + name + ")", nil
		}
		return name, nil
	}
	if pn, ok := obj.(*types2.PkgName); ok {
		return p.alias(pn.Imported()), nil
	}
	pkg := obj.Pkg()
	if pkg == nil {
		if typ, ok := obj.(*types2.TypeName); ok {
			if name := p.builtinTypeName(typ); name != "" {
				return name, nil
			}
		}
		return n.Value, nil
	}
	member := sels[n] || ctEjectMember(obj)
	if !member && obj.Parent() != pkg.Scope() {
		return n.Value, nil
	}
	foreign := pkg.Path() != p.consumer.Path()
	if foreign && !obj.Exported() {
		return "", p.unexported(n.Pos(), obj.Name(), pkg.Path())
	}
	switch {
	case member:
		return n.Value, nil
	case foreign:
		return p.alias(pkg) + "." + obj.Name(), nil
	}
	return obj.Name(), nil
}

// ctEjectTraceSites returns the trace site declarations that the lowering of
// comptime instances adds to the package files, by name. Their names hold a
// middle dot, so the ejected text cannot spell them.
func ctEjectTraceSites(files []*syntax.File) map[string]*syntax.VarDecl {
	sites := make(map[string]*syntax.VarDecl)
	for _, file := range files {
		for _, decl := range file.DeclList {
			if d, ok := decl.(*syntax.VarDecl); ok && len(d.NameList) == 1 && strings.HasPrefix(d.NameList[0].Value, ctTraceSite) {
				sites[d.NameList[0].Value] = d
			}
		}
	}
	return sites
}

// siteName names, per printed instance, a trace site that a lowered
// failure path of the instance passes by address, and records its
// declaration for the text after the instance.
func (p *ctEjectPrinter) siteName(v *types2.Var) (string, error) {
	if name, ok := p.siteNames[v]; ok {
		return name, nil
	}
	fields := make(map[string]string)
	if lit, ok := p.sites[v.Name()].Values.(*syntax.CompositeLit); ok {
		for _, elem := range lit.ElemList {
			kv, _ := elem.(*syntax.KeyValueExpr)
			if kv == nil {
				continue
			}
			key, _ := kv.Key.(*syntax.Name)
			value, _ := kv.Value.(*syntax.BasicLit)
			if key != nil && value != nil {
				fields[key.Value] = value.Value
			}
		}
	}
	if fields["File"] == "" || fields["Line"] == "" {
		return "", fmt.Errorf("%s: comptime trace site %s has no file and line", v.Pos(), v.Name())
	}
	name := p.own + "_site" + strconv.Itoa(len(p.siteNames))
	if p.siteNames == nil {
		p.siteNames = make(map[*types2.Var]string)
	}
	p.siteNames[v] = name
	rt := p.alias(types2.NewPackage(rtImportPath, "rt"))
	p.siteText = append(p.siteText, fmt.Sprintf("var %s = %s.Site{File: %s, Line: %s}", name, rt, fields["File"], fields["Line"]))
	return name, nil
}

func (p *ctEjectPrinter) unexported(pos syntax.Pos, name, path string) error {
	return &CtEjectRefusal{pos, fmt.Sprintf("[comptime::unexported_in_exported] a comptime instance ejected into package %s names unexported %s of package %s", p.consumer.Path(), name, path)}
}

func (p *ctEjectPrinter) constText(c *types2.Const) string {
	text := renderExpr(constExactExpr(c.Pos(), c.Val()))
	if basic, ok := c.Type().(*types2.Basic); ok && basic.Info()&types2.IsUntyped != 0 {
		return text
	}
	return p.typeText(c.Type()) + "(" + text + ")"
}

func (p *ctEjectPrinter) constMapText(n *syntax.Name, ref types2.LogosCtConstMapRef, obj types2.Object) (string, error) {
	helper, ok := obj.(*types2.Func)
	if !ok || helper.Pkg() == nil {
		return "", fmt.Errorf("%s: comptime const map helper for %s.%s without a checked function", n.Pos(), ref.Path, ref.Name)
	}
	if ref.Path == p.consumer.Path() {
		return helper.Name(), nil
	}
	if m := helper.Pkg().Scope().Lookup(ref.Name); m == nil || !m.Exported() {
		return "", p.unexported(n.Pos(), ref.Name, ref.Path)
	}
	owner := p.alias(helper.Pkg()) + "." + ref.Name
	sig := helper.Signature()
	switch ref.Role {
	case types2.LogosCtMapLookup:
		key := p.typeText(sig.Params().At(0).Type())
		val := p.typeText(sig.Results().At(0).Type())
		return fmt.Sprintf("func(_logos_k %s) (%s, bool) { _logos_v, _logos_ok := %s[_logos_k]; return _logos_v, _logos_ok }", key, val, owner), nil
	case types2.LogosCtMapMaterialize:
		return fmt.Sprintf("func() %s { return %s }", p.typeText(sig.Results().At(0).Type()), owner), nil
	}
	return p.alias(types2.NewPackage(rtImportPath, "rt")) + ".SortedAllDynamic(" + owner + ")", nil
}

func ctEjectMember(obj types2.Object) bool {
	switch obj := obj.(type) {
	case *types2.Var:
		return obj.IsField()
	case *types2.Func:
		return obj.Signature().Recv() != nil
	}
	return false
}

// CtEjectRefusal is a comptime instance that logos eject cannot print.
type CtEjectRefusal struct {
	Pos syntax.Pos
	Msg string
}

func (e *CtEjectRefusal) Error() string { return fmt.Sprintf("%s: %s", e.Pos, e.Msg) }

func ctEjectDeclNames(decl syntax.Node) []*syntax.Name {
	switch d := decl.(type) {
	case *syntax.FuncDecl:
		if d.Recv == nil {
			return []*syntax.Name{d.Name}
		}
	case *syntax.VarDecl:
		return d.NameList
	case *syntax.ConstDecl:
		return d.NameList
	case *syntax.TypeDecl:
		return []*syntax.Name{d.Name}
	}
	return nil
}

func ctEjectUngrouped(decl syntax.Node) syntax.Node {
	switch d := decl.(type) {
	case *syntax.VarDecl:
		c := *d
		c.Group = nil
		return &c
	case *syntax.ConstDecl:
		c := *d
		c.Group = nil
		return &c
	case *syntax.TypeDecl:
		c := *d
		c.Group = nil
		return &c
	}
	return decl
}

func ctEjectLocals(roots []syntax.Node, facts *types2.Info) map[string]bool {
	locals := make(map[string]bool)
	for _, root := range roots {
		syntax.Inspect(root, func(n syntax.Node) bool {
			if name, ok := n.(*syntax.Name); ok {
				if obj := facts.Defs[name]; obj != nil && obj.Pkg() != nil && obj.Parent() != obj.Pkg().Scope() {
					locals[name.Value] = true
				}
			}
			return true
		})
	}
	return locals
}

func (p *ctEjectPrinter) edits(src []byte) []Edit {
	var out []Edit
	if len(p.added) != 0 {
		var b strings.Builder
		for _, imp := range p.added {
			fmt.Fprintf(&b, "\n\nimport %s %q", imp.name, imp.path)
		}
		pos := p.file.PkgName.Pos()
		at := syntax.MakePos(p.file.Pos().FileBase(), pos.Line(), pos.Col()+uint(len(p.file.PkgName.Value)))
		out = append(out, Edit{Start: at, End: at, Text: b.String()})
	}
	line := uint(1 + bytes.Count(src, []byte{'\n'}))
	col := uint(len(src) - bytes.LastIndexByte(src, '\n'))
	end := syntax.MakePos(p.file.Pos().FileBase(), line, col)
	return append(out, Edit{Start: end, End: end, Text: p.text.String() + "\n"})
}
