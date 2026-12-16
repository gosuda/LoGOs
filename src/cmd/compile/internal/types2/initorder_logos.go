// Copyright 2014 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package types2

import (
	"cmd/compile/internal/syntax"
	"cmp"
	"maps"
	"slices"
)

// LogosCtInitOrder recomputes package variable order after LogosCtFinish.
// The compiler must preserve the checked call-site nodes used by the writer
// and bind prepared uses to this checker's package objects. Prepared helper
// data remains in its separate schedule.
func (check *Checker) LogosCtInitOrder() (err error) {
	if check.firstErr != nil || len(check.LogosCtPrepared) == 0 {
		return nil
	}
	var prepared map[string]*LogosCtInst
	for _, inst := range check.LogosCtPrepared {
		if inst.Pkg == check.pkg {
			if prepared == nil {
				prepared = make(map[string]*LogosCtInst)
			}
			prepared[inst.ID] = inst
		}
	}
	if len(prepared) == 0 {
		return nil
	}
	defer check.handleBailout(&err)
	graph := logosInitGraph{
		check:     check,
		objects:   maps.Clone(check.objMap),
		prepared:  prepared,
		instances: make(map[logosInitInstance]*Func),
		ordinals:  make(map[*syntax.Name]int),
		uses:      make(map[*declInfo][]logosInitUse),
	}
	for _, generic := range check.LogosCtGenerics {
		for ordinal, edge := range generic.Edges {
			graph.ordinals[edge.Site] = ordinal
		}
	}
	graph.rebindOrdinaryDecls()
	if len(graph.instances) != 0 || graph.rewritten {
		nodes := dependencyGraph(graph.objects)
		check.initOrderFor(graph.objects, nodes)
		if check.firstErr == nil && len(graph.restored) != 0 {
			graph.recordInitEdges(nodes)
		}
	}
	return
}

type logosInitInstance struct {
	origin *Func
	id     string
}

type logosInitUse struct {
	origin *Func
	site   *syntax.Name
	id     string
}

type logosInitGraph struct {
	check     *Checker
	objects   map[Object]*declInfo
	prepared  map[string]*LogosCtInst
	instances map[logosInitInstance]*Func
	ordinals  map[*syntax.Name]int
	uses      map[*declInfo][]logosInitUse
	restored  map[Object][]*Func
	rewritten bool
}

func (g *logosInitGraph) rebindOrdinaryDecls() {
	rewritten := make(map[*declInfo]*declInfo)
	for _, obj := range g.check.objList {
		original := g.check.objMap[obj]
		decl, seen := rewritten[original]
		if !seen {
			decl = original
			if deps := g.rebindUses(obj, original, nil); deps != nil {
				g.rewritten = true
				copy := *original
				copy.deps = deps
				decl = &copy
			}
			rewritten[original] = decl
		}
		g.objects[obj] = decl
	}
}

func (g *logosInitGraph) checkedUse(info *Info, site *syntax.Name, fn *Func) logosInitUse {
	if inst := g.check.LogosCtPrepared[fn]; inst != nil {
		return logosInitUse{origin: inst.Origin, id: inst.ID}
	}
	return logosInitUse{origin: fn.Origin(), site: site, id: info.LogosCtSiteKeys[site]}
}

func (g *logosInitGraph) ordinaryUses(decl *declInfo) []logosInitUse {
	if uses, ok := g.uses[decl]; ok {
		return uses
	}
	var uses []logosInitUse
	visit := func(n syntax.Node) bool {
		site, ok := n.(*syntax.Name)
		if !ok {
			return true
		}
		fn, ok := g.check.Uses[site].(*Func)
		if !ok || fn.Pkg() != g.check.pkg {
			return true
		}
		use := g.checkedUse(g.check.Info, site, fn)
		sig := use.origin.Signature()
		if use.id != "" || sig.TypeParams().Len() != 0 || sig.RecvTypeParams().Len() != 0 {
			uses = append(uses, use)
		}
		return true
	}
	if decl.fdecl != nil && decl.fdecl.Body != nil {
		syntax.Inspect(decl.fdecl.Body, visit)
	}
	if decl.vtyp != nil {
		syntax.Inspect(decl.vtyp, visit)
	}
	if decl.init != nil {
		syntax.Inspect(decl.init, visit)
	}
	g.uses[decl] = uses
	return uses
}

func (g *logosInitGraph) useID(use logosInitUse, children []string) string {
	if use.id != "" {
		return use.id
	}
	if ordinal, ok := g.ordinals[use.site]; ok && ordinal < len(children) {
		return children[ordinal]
	}
	return ""
}

func (g *logosInitGraph) isLocalOrigin(origin *Func) bool {
	return origin != nil && origin.Pkg() == g.check.pkg && g.check.objMap[origin] != nil
}

func (g *logosInitGraph) specialized(use logosInitUse, children []string) bool {
	id := g.useID(use, children)
	return id != "" && (g.prepared[id] != nil || g.check.LogosCtGraph[id] != nil)
}

func (g *logosInitGraph) restorable(use logosInitUse, decl *declInfo) bool {
	return g.isLocalOrigin(use.origin) && !decl.deps[use.origin]
}

func (g *logosInitGraph) rebindUses(dependent Object, decl *declInfo, children []string) map[Object]bool {
	uses := g.ordinaryUses(decl)
	var deps map[Object]bool
	for _, use := range uses {
		if g.specialized(use, children) || g.restorable(use, decl) {
			deps = make(map[Object]bool, len(decl.deps)+1)
			maps.Copy(deps, decl.deps)
			break
		}
	}
	if deps == nil {
		return nil
	}
	for _, use := range uses {
		delete(deps, use.origin)
	}
	for _, use := range uses {
		if target := g.instance(use.origin, g.useID(use, children)); target != nil {
			deps[target] = true
		} else if decl.deps[use.origin] || g.restorable(use, decl) {
			deps[use.origin] = true
			if !decl.deps[use.origin] {
				g.restoreEdge(dependent, use.origin)
			}
		}
	}
	return deps
}

func (g *logosInitGraph) instance(origin *Func, id string) *Func {
	if id == "" {
		return nil
	}
	key := logosInitInstance{origin, id}
	if node := g.instances[key]; node != nil {
		return node
	}
	prepared := g.prepared[id]
	children := g.check.LogosCtGraph[id]
	original := g.check.objMap[origin]
	if prepared == nil && (original == nil || children == nil) {
		return nil
	}
	node := NewFunc(origin.Pos(), g.check.pkg, origin.Name(), origin.Signature())
	node.setOrder(uint32(len(g.objects) + 1))
	g.instances[key] = node
	decl := new(declInfo)
	g.objects[node] = decl
	if prepared != nil {
		g.preparedBodyDeps(prepared, decl, node)
	} else if deps := g.rebindUses(node, original, children); deps != nil {
		decl.deps = deps
	} else {
		decl.deps = original.deps
	}
	return node
}

func (g *logosInitGraph) preparedBodyDeps(inst *LogosCtInst, decl *declInfo, dependent Object) {
	info := inst.Info
	var functions map[*Func]*syntax.BlockStmt
	for _, helper := range inst.Helpers {
		if fn, ok := helper.(*syntax.FuncDecl); ok {
			if functions == nil {
				functions = make(map[*Func]*syntax.BlockStmt)
			}
			functions[info.Defs[fn.Name].(*Func)] = fn.Body
		}
	}
	bodies := []*syntax.BlockStmt{inst.Decl.Body}
	visit := func(n syntax.Node) bool {
		site, ok := n.(*syntax.Name)
		if !ok {
			return true
		}
		obj := info.Uses[site]
		if fn, ok := obj.(*Func); ok {
			if body := functions[fn]; body != nil {
				bodies = append(bodies, body)
				delete(functions, fn)
				return true
			}
			use := g.checkedUse(info, site, fn)
			if target := g.instance(use.origin, use.id); target != nil {
				decl.addDep(target)
				return true
			}
			if g.isLocalOrigin(use.origin) {
				decl.addDep(use.origin)
				if fn != use.origin {
					g.restoreEdge(dependent, use.origin)
				}
			}
			return true
		}
		if g.check.objMap[obj] != nil {
			decl.addDep(obj)
		}
		return true
	}
	for i := 0; i < len(bodies); i++ {
		syntax.Inspect(bodies[i], visit)
	}
}

func (g *logosInitGraph) restoreEdge(dependent Object, origin *Func) {
	if !g.check.conf.LogosCtEject {
		return
	}
	if g.restored == nil {
		g.restored = make(map[Object][]*Func)
	}
	g.restored[dependent] = append(g.restored[dependent], origin)
}

func (g *logosInitGraph) recordInitEdges(nodes []*graphNode) {
	emitted := maps.Clone(g.objects)
	for obj, origins := range g.restored {
		decl := *emitted[obj]
		decl.deps = maps.Clone(decl.deps)
		for _, fn := range origins {
			delete(decl.deps, fn)
		}
		emitted[obj] = &decl
	}
	visible := make(map[dependency]map[dependency]bool)
	for _, n := range dependencyGraph(emitted) {
		if len(n.succ) == 0 {
			continue
		}
		deps := make(map[dependency]bool, len(n.succ))
		for dep := range n.succ {
			deps[dep.obj] = true
		}
		visible[n.obj] = deps
	}
	missing := make(map[*Var][]*Var)
	var project func(*graphNode, *Var)
	project = func(n *graphNode, target *Var) {
		if visible[n.obj][target] {
			return
		}
		if visible[n.obj] == nil {
			visible[n.obj] = make(map[dependency]bool)
		}
		visible[n.obj][target] = true
		if v, ok := n.obj.(*Var); ok {
			missing[v] = append(missing[v], target)
			return
		}
		for consumer := range n.pred {
			project(consumer, target)
		}
	}
	for _, n := range nodes {
		for dep := range n.succ {
			if target, ok := dep.obj.(*Var); ok {
				project(n, target)
			}
		}
	}
	for _, deps := range missing {
		slices.SortFunc(deps, func(a, b *Var) int { return cmp.Compare(a.order(), b.order()) })
	}
	g.check.Info.LogosCtInitWitnesses = missing
}
