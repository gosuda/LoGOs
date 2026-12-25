// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package logos

import (
	"bytes"

	"cmd/compile/internal/syntax"
	"cmd/compile/internal/types2"
)

type pendingSite struct {
	kind  string
	start int
	end   int
	fixed *int
}

type hintCollector struct {
	info *types2.Info
	file *hintFile
	qual types2.Qualifier
}

func (h *Hints) AddFile(pkg *types2.Package, info *types2.Info, file *syntax.File, src []byte) {
	f := newHintFile(file.Pos().FileBase().Filename(), src)
	h.byFile[file] = f
	h.byName[f.hints.File] = f
	h.byName[hintFileKey(f.hints.File)] = f
	c := &hintCollector{info: info, file: f, qual: hintQualifier(pkg)}
	syntax.Inspect(file, c.visit)
}

func hintQualifier(pkg *types2.Package) types2.Qualifier {
	return func(p *types2.Package) string {
		if p == pkg {
			return ""
		}
		return p.Name()
	}
}

func (c *hintCollector) visit(n syntax.Node) bool {
	switch n := n.(type) {
	case *syntax.Name:
		c.narrowedUse(n)
	case *syntax.SwitchStmt:
		c.unionSwitch(n.Tag)
	case *syntax.SwitchExpr:
		c.unionSwitch(n.Tag)
		c.spanSite(n.Pos(), len("switch"), SiteSwitchExpr)
	case *syntax.InterpExpr:
		c.interp(n)
	case *syntax.TryExpr:
		c.try(n)
	case *syntax.ErrdeferStmt:
		c.spanSite(n.Pos(), len("errdefer"), SiteErrdefer)
	case *syntax.ScopeDeferStmt:
		c.twoWordsSite(n.Pos(), "scope", "defer", SiteScopeDefer)
	case *syntax.CallStmt:
		if n.Tok.String() == "defer" {
			if _, ok := syntax.Unparen(n.Call).(*syntax.TryExpr); ok {
				c.spanSite(n.Pos(), len("defer"), SiteCheckedDefer)
			}
		}
	case *syntax.GroupStmt:
		c.twoWordsSite(n.Pos(), "go", "group", SiteGoGroup)
	case *syntax.CoalesceExpr:
		c.spanSite(n.Pos(), 2, SiteCoalesce)
	case *syntax.OptSelectExpr:
		c.spanSite(n.Pos(), 2, SiteOptSelect)
	case *syntax.LambdaExpr:
		c.spanSite(n.Arrow, 2, SiteLambda)
	case *syntax.SpreadExpr:
		c.spanSite(n.Pos(), 2, SiteSpread)
	case *syntax.YieldStmt:
		c.spanSite(n.Pos(), len("yield"), SiteYield)
	}
	return true
}

func (f *hintFile) offset(pos syntax.Pos) (int, bool) {
	return f.index.offsetOf(int(pos.Line()), int(pos.Col()))
}

func (f *hintFile) rangeOf(start, end int) HintRange {
	return HintRange{Start: f.index.pos(start), End: f.index.pos(end)}
}

func (c *hintCollector) narrowedUse(n *syntax.Name) {
	v, ok := c.info.Uses[n].(*types2.Var)
	if !ok || hintOption(v.Type()) == nil {
		return
	}
	used := recordedType(c.info, n)
	if used == nil || types2.Identical(used, v.Type()) {
		return
	}
	off, ok := c.file.offset(n.Pos())
	if !ok {
		return
	}
	c.file.hints.Narrowed = append(c.file.hints.Narrowed, NarrowHint{
		Position: c.file.index.pos(off + len(n.Value)),
		Name:     n.Value,
		Type:     types2.TypeString(used, c.qual),
	})
}

func hintOption(t types2.Type) *types2.Option {
	switch t := types2.Unalias(t).(type) {
	case *types2.Option:
		return t
	case *types2.Named:
		o, _ := t.Underlying().(*types2.Option)
		return o
	}
	return nil
}

func recordedType(info *types2.Info, e syntax.Expr) types2.Type {
	if info.Types != nil {
		return info.Types[e].Type
	}
	return e.GetTypeInfo().Type
}

func (c *hintCollector) unionSwitch(tag syntax.Expr) {
	guard, ok := tag.(*syntax.TypeSwitchGuard)
	if !ok {
		return
	}
	t := c.info.TypeOf(guard.X)
	members, ok := types2.LogosUnionTerms(t)
	off, hasPosition := c.file.offset(guard.Pos())
	if !ok || !hasPosition {
		return
	}
	names := make([]string, len(members))
	for i, m := range members {
		names[i] = types2.TypeString(m, c.qual)
	}
	c.file.hints.Unions = append(c.file.hints.Unions, UnionHint{
		Position: c.file.index.pos(off),
		Type:     types2.TypeString(t, c.qual),
		Members:  names,
	})
}

func (c *hintCollector) interp(e *syntax.InterpExpr) {
	kinds := make([]types2.LogosInterpKind, len(e.Exprs))
	for i, op := range e.Exprs {
		k, ok := types2.LogosInterpKindOf(c.info.TypeOf(op))
		if !ok {
			return
		}
		kinds[i] = k
	}
	start, ok := c.file.offset(e.Pos())
	if !ok {
		return
	}
	fixed := InterpFixedBytes(e.Parts, kinds)
	c.file.pending = append(c.file.pending, pendingSite{kind: SiteInterp, start: start, end: start + len(e.Raw), fixed: &fixed})
}

func (c *hintCollector) try(t *syntax.TryExpr) {
	c.spanSite(t.Pos(), 1, SiteTry)
}

func (c *hintCollector) spanSite(pos syntax.Pos, length int, kind string) {
	start, ok := c.file.offset(pos)
	if !ok || start+length > len(c.file.index.src) {
		return
	}
	c.file.pending = append(c.file.pending, pendingSite{kind: kind, start: start, end: start + length})
}

func (c *hintCollector) twoWordsSite(pos syntax.Pos, first, second, kind string) {
	start, ok := c.file.offset(pos)
	if !ok {
		return
	}
	rest := c.file.index.src[start:]
	if !bytes.HasPrefix(rest, []byte(first)) {
		return
	}
	i := len(first)
	for i < len(rest) && isSpace(rest[i]) {
		i++
	}
	if i == len(first) || !bytes.HasPrefix(rest[i:], []byte(second)) {
		return
	}
	c.file.pending = append(c.file.pending, pendingSite{kind: kind, start: start, end: start + i + len(second)})
}

type editSpan struct {
	start int
	end   int
	text  string
}

func (f *hintFile) editSpans(edits []Edit) []editSpan {
	var spans []editSpan
	for _, e := range edits {
		start, ok1 := f.offset(e.Start)
		end, ok2 := f.offset(e.End)
		if ok1 && ok2 && end > start {
			spans = append(spans, editSpan{start: start, end: end, text: e.Text})
		}
	}
	return spans
}

func coveringEdit(spans []editSpan, off int) (editSpan, bool) {
	var best editSpan
	found := false
	for _, s := range spans {
		if s.start <= off && off < s.end {
			if !found || (s.end-s.start) < (best.end-best.start) {
				best = s
				found = true
			}
		}
	}
	return best, found
}

func (h *Hints) Lowered(file *syntax.File, edits []Edit) {
	f := h.byFile[file]
	if f == nil {
		return
	}
	spans := f.editSpans(edits)
	for _, p := range f.pending {
		if e, ok := coveringEdit(spans, p.start); ok {
			f.hints.Sites = append(f.hints.Sites, SiteHint{Range: f.rangeOf(p.start, p.end), Kind: p.kind, Lowered: e.text, FixedBytes: p.fixed})
		}
	}
	f.pending = nil
	for _, e := range spans {
		f.constSite(e)
	}
}

func (f *hintFile) constSite(e editSpan) {
	kind, end, ok := constKeywords(f.index.src, e.start)
	if !ok {
		return
	}
	f.hints.Sites = append(f.hints.Sites, SiteHint{Range: f.rangeOf(e.start, end), Kind: kind, Lowered: e.text})
}

func constKeywords(src []byte, off int) (kind string, end int, ok bool) {
	rest := src[off:]
	if !bytes.HasPrefix(rest, []byte("const")) {
		return "", 0, false
	}
	word := len("const")
	for word < len(rest) && isSpace(rest[word]) {
		word++
	}
	if word == len("const") {
		return "", 0, false
	}
	stop := word
	for stop < len(rest) && rest[stop] >= 'a' && rest[stop] <= 'z' {
		stop++
	}
	switch string(rest[word:stop]) {
	case "for":
		return SiteConstFor, off + stop, true
	case "switch":
		return SiteConstSwitch, off + stop, true
	}
	return "", 0, false
}

func (h *Hints) Rodata(file *syntax.File) {
	f := h.byFile[file]
	if f == nil {
		return
	}
	for _, decl := range file.DeclList {
		vd, ok := decl.(*syntax.VarDecl)
		if !ok {
			continue
		}
		for _, name := range vd.NameList {
			if IsRodata(h.pkgPath, name.Value) {
				f.rodata(name)
			}
		}
	}
}

func (f *hintFile) rodata(name *syntax.Name) {
	off, ok := f.offset(name.Pos())
	if !ok {
		return
	}
	f.addAlloc(AllocHint{
		Position: f.index.pos(off),
		Tier:     TierRodata,
		Message:  name.Value + " is placed in read-only data",
	})
}
