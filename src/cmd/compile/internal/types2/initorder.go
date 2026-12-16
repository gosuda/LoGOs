// Copyright 2014 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package types2

import (
	"cmd/compile/internal/syntax"
	"cmp"
	"container/heap"
	"fmt"
	. "internal/types/errors"
	"maps"
	"slices"
	"sort"
)

// initOrder computes the Info.InitOrder for package variables.
func (check *Checker) initOrder() {
	check.initOrderFor(check.objMap, dependencyGraph(check.objMap))
}

func (check *Checker) initOrderFor(objMap map[Object]*declInfo, nodes []*graphNode) {
	// An InitOrder may already have been computed if a package is
	// built from several calls to (*Checker).Files. Clear it.
	check.Info.InitOrder = check.Info.InitOrder[:0]

	pq := nodeQueue(nodes)
	heap.Init(&pq)

	const debug = false
	if debug {
		fmt.Printf("Computing initialization order for %s\n\n", check.pkg)
		fmt.Println("Object dependency graph:")
		for obj, d := range objMap {
			// only print objects that may appear in the dependency graph
			if obj, _ := obj.(dependency); obj != nil {
				if len(d.deps) > 0 {
					fmt.Printf("\t%s depends on\n", obj.Name())
					for dep := range d.deps {
						fmt.Printf("\t\t%s\n", dep.Name())
					}
				} else {
					fmt.Printf("\t%s has no dependencies\n", obj.Name())
				}
			}
		}
		fmt.Println()

		fmt.Println("Transposed object dependency graph (functions eliminated):")
		for _, n := range pq {
			fmt.Printf("\t%s depends on %d nodes\n", n.obj.Name(), n.ndeps)
			for p := range n.pred {
				fmt.Printf("\t\t%s is dependent\n", p.obj.Name())
			}
		}
		fmt.Println()

		fmt.Println("Processing nodes:")
	}

	// Determine initialization order by removing the highest priority node
	// (the one with the fewest dependencies) and its edges from the graph,
	// repeatedly, until there are no nodes left.
	// In a valid Go program, those nodes always have zero dependencies (after
	// removing all incoming dependencies), otherwise there are initialization
	// cycles.
	emitted := make(map[*declInfo]bool)
	for len(pq) > 0 {
		// get the next node
		n := heap.Pop(&pq).(*graphNode)

		if debug {
			fmt.Printf("\t%s (src pos %d) depends on %d nodes now\n",
				n.obj.Name(), n.obj.order(), n.ndeps)
		}

		// if n still depends on other nodes, we have a cycle
		if n.ndeps > 0 {
			cycle := findPath(objMap, n.obj, n.obj, make(map[Object]bool))
			// If n.obj is not part of the cycle (e.g., n.obj->b->c->d->c),
			// cycle will be nil. Don't report anything in that case since
			// the cycle is reported when the algorithm gets to an object
			// in the cycle.
			// Furthermore, once an object in the cycle is encountered,
			// the cycle will be broken (dependency count will be reduced
			// below), and so the remaining nodes in the cycle don't trigger
			// another error (unless they are part of multiple cycles).
			if cycle != nil {
				check.reportCycle(cycle)
			}
			// Ok to continue, but the variable initialization order
			// will be incorrect at this point since it assumes no
			// cycle errors.
		}

		// reduce dependency count of all dependent nodes
		// and update priority queue
		for p := range n.pred {
			p.ndeps--
			heap.Fix(&pq, p.index)
		}

		// record the init order for variables with initializers only
		v, _ := n.obj.(*Var)
		info := objMap[v]
		if v == nil || !info.hasInitializer() {
			continue
		}

		// n:1 variable declarations such as: a, b = f()
		// introduce a node for each lhs variable (here: a, b);
		// but they all have the same initializer - emit only
		// one, for the first variable seen
		if emitted[info] {
			continue // initializer already emitted, if any
		}
		emitted[info] = true

		infoLhs := info.lhs // possibly nil (see declInfo.lhs field comment)
		if infoLhs == nil {
			infoLhs = []*Var{v}
		}
		init := &Initializer{infoLhs, info.init}
		check.Info.InitOrder = append(check.Info.InitOrder, init)
	}

	if debug {
		fmt.Println()
		fmt.Println("Initialization order:")
		for _, init := range check.Info.InitOrder {
			fmt.Printf("\t%s\n", init)
		}
		fmt.Println()
	}
}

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

// findPath returns the (reversed) list of objects []Object{to, ... from}
// such that there is a path of object dependencies from 'from' to 'to'.
// If there is no such path, the result is nil.
func findPath(objMap map[Object]*declInfo, from, to Object, seen map[Object]bool) []Object {
	if seen[from] {
		return nil
	}
	seen[from] = true

	// sort deps for deterministic result
	var deps []Object
	for d := range objMap[from].deps {
		deps = append(deps, d)
	}
	sort.Slice(deps, func(i, j int) bool {
		return deps[i].order() < deps[j].order()
	})

	for _, d := range deps {
		if d == to {
			return []Object{d}
		}
		if P := findPath(objMap, d, to, seen); P != nil {
			return append(P, d)
		}
	}

	return nil
}

// reportCycle reports an error for the given cycle.
func (check *Checker) reportCycle(cycle []Object) {
	obj := cycle[0]

	// report a more concise error for self references
	if len(cycle) == 1 {
		check.errorf(obj, InvalidInitCycle, "initialization cycle: %s refers to itself", obj.Name())
		return
	}

	err := check.newError(InvalidInitCycle)
	err.addf(obj, "initialization cycle for %s", obj.Name())
	// "cycle[i] refers to cycle[j]" for (i,j) = (0,n-1), (n-1,n-2), ..., (1,0) for len(cycle) = n.
	for j := len(cycle) - 1; j >= 0; j-- {
		next := cycle[j]
		err.addf(obj, "%s refers to %s", obj.Name(), next.Name())
		obj = next
	}
	err.report()
}

// ----------------------------------------------------------------------------
// Object dependency graph

// A dependency is an object that may be a dependency in an initialization
// expression. Only constants, variables, and functions can be dependencies.
// Constants are here because constant expression cycles are reported during
// initialization order computation.
type dependency interface {
	Object
	isDependency()
}

// A graphNode represents a node in the object dependency graph.
// Each node p in n.pred represents an edge p->n, and each node
// s in n.succ represents an edge n->s; with a->b indicating that
// a depends on b.
type graphNode struct {
	obj        dependency // object represented by this node
	pred, succ nodeSet    // consumers and dependencies of this node (lazily initialized)
	index      int        // node index in graph slice/priority queue
	ndeps      int        // number of outstanding dependencies before this object can be initialized
}

// cost returns the cost of removing this node, which involves copying each
// predecessor to each successor (and vice-versa).
func (n *graphNode) cost() int {
	return len(n.pred) * len(n.succ)
}

type nodeSet map[*graphNode]bool

func (s *nodeSet) add(p *graphNode) {
	if *s == nil {
		*s = make(nodeSet)
	}
	(*s)[p] = true
}

// dependencyGraph computes the object dependency graph from the given objMap,
// with any function nodes removed. The resulting graph contains only constants
// and variables.
func dependencyGraph(objMap map[Object]*declInfo) []*graphNode {
	// M is the dependency (Object) -> graphNode mapping
	M := make(map[dependency]*graphNode)
	for obj := range objMap {
		// only consider nodes that may be an initialization dependency
		if obj, _ := obj.(dependency); obj != nil {
			M[obj] = &graphNode{obj: obj}
		}
	}

	// compute edges for graph M
	// (We need to include all nodes, even isolated ones, because they still need
	// to be scheduled for initialization in correct order relative to other nodes.)
	for obj, n := range M {
		// for each dependency obj -> d (= deps[i]), create graph edges n->s and s->n
		for d := range objMap[obj].deps {
			// only consider nodes that may be an initialization dependency
			if d, _ := d.(dependency); d != nil {
				d := M[d]
				n.succ.add(d)
				d.pred.add(n)
			}
		}
	}

	var G, funcG []*graphNode // separate non-functions and functions
	for _, n := range M {
		if _, ok := n.obj.(*Func); ok {
			funcG = append(funcG, n)
		} else {
			G = append(G, n)
		}
	}

	// remove function nodes and collect remaining graph nodes in G
	// (Mutually recursive functions may introduce cycles among themselves
	// which are permitted. Yet such cycles may incorrectly inflate the dependency
	// count for variables which in turn may not get scheduled for initialization
	// in correct order.)
	//
	// Note that because we recursively copy predecessors and successors
	// throughout the function graph, the cost of removing a function at
	// position X is proportional to cost * (len(funcG)-X). Therefore, we should
	// remove high-cost functions last.
	slices.SortFunc(funcG, func(a, b *graphNode) int {
		return cmp.Compare(a.cost(), b.cost())
	})
	for _, n := range funcG {
		// connect each predecessor p of n with each successor s
		// and drop the function node (don't collect it in G)
		for p := range n.pred {
			// ignore self-cycles
			if p != n {
				// Each successor s of n becomes a successor of p, and
				// each predecessor p of n becomes a predecessor of s.
				for s := range n.succ {
					// ignore self-cycles
					if s != n {
						p.succ.add(s)
						s.pred.add(p)
					}
				}
				delete(p.succ, n) // remove edge to n
			}
		}
		for s := range n.succ {
			delete(s.pred, n) // remove edge to n
		}
	}

	// fill in index and ndeps fields
	for i, n := range G {
		n.index = i
		n.ndeps = len(n.succ)
	}

	return G
}

// ----------------------------------------------------------------------------
// Priority queue

// nodeQueue implements the container/heap interface;
// a nodeQueue may be used as a priority queue.
type nodeQueue []*graphNode

func (a nodeQueue) Len() int { return len(a) }

func (a nodeQueue) Swap(i, j int) {
	x, y := a[i], a[j]
	a[i], a[j] = y, x
	x.index, y.index = j, i
}

func (a nodeQueue) Less(i, j int) bool {
	x, y := a[i], a[j]

	// Prioritize all constants before non-constants. See go.dev/issue/66575/.
	_, xConst := x.obj.(*Const)
	_, yConst := y.obj.(*Const)
	if xConst != yConst {
		return xConst
	}

	// nodes are prioritized by number of incoming dependencies (1st key)
	// and source order (2nd key)
	return x.ndeps < y.ndeps || x.ndeps == y.ndeps && x.obj.order() < y.obj.order()
}

func (a *nodeQueue) Push(x any) {
	panic("unreachable")
}

func (a *nodeQueue) Pop() any {
	n := len(*a)
	x := (*a)[n-1]
	x.index = -1 // for safety
	*a = (*a)[:n-1]
	return x
}
