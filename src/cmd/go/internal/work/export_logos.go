// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package work

import (
	"context"

	"cmd/go/internal/load"
)

// BuildLogosExports compiles the changed packages in a fresh graph. The caller
// gives every transitive importer a fresh identity too, so a first-graph
// action can match only a package whose entire import closure is unchanged.
func (b *Builder) BuildLogosExports(ctx context.Context, owners []*load.Package) error {
	next := NewBuilder("", b.getVendorDir)
	next.IsCmdList = true
	next.NeedExport = true
	next.AllowErrors = b.AllowErrors
	for _, p := range load.PackageList(owners) {
		key := cacheKey{"build", p}
		a := b.actionCache[key]
		if a == nil || a.Failed != nil || p.Error != nil || p.Incomplete {
			continue
		}
		if a.Mode == "build-install" {
			a = a.Deps[0]
		}
		if a.Mode != "build" || a.Failed != nil || p.Export == "" || p.BuildID == "" || p.BuildID != a.buildID {
			continue
		}
		dep := &Action{Mode: "build", Package: p, built: p.Export, buildID: a.buildID, actionID: a.actionID, exportID: a.exportID}
		for _, imp := range p.Internal.Imports {
			if d := next.actionCache[cacheKey{"build", imp}]; d != nil {
				dep.Deps = append(dep.Deps, d)
			}
		}
		next.actionCache[key] = dep
	}
	root := new(Action)
	for _, p := range owners {
		root.Deps = append(root.Deps, next.CompileAction(ModeBuild, ModeBuild, p))
	}
	next.Do(ctx, root)
	return next.Close()
}
