// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vet

import (
	"context"

	"cmd/go/internal/base"
	"cmd/go/internal/cache"
	"cmd/go/internal/load"
	"cmd/go/internal/modload"
	"cmd/go/internal/work"
)

func closeVetCache(c cache.Cache) {
	if err := c.Close(); err != nil {
		base.Errorf("go: failed to trim cache: %v", err)
	}
}

func isLogosProductionPackage(p *load.Package) bool {
	return p.IsLogos() && !p.IsTestOnly()
}

func compileLogosProduction(ctx context.Context, ld *modload.Loader, pkgs []*load.Package) {
	b := work.NewBuilder("", ld.VendorDirOrEmpty)
	b.VetLogos = true
	defer func() {
		if err := b.Close(); err != nil {
			base.Fatal(err)
		}
	}()
	root := &work.Action{Mode: "logos vet production"}
	for _, p := range pkgs {
		if !isLogosProductionPackage(p) {
			continue
		}
		root.Deps = append(root.Deps, b.CompileAction(work.ModeBuild, work.ModeBuild, p))
	}
	b.DoWithOpenCache(ctx, root)
	if root.Failed != nil {
		base.SetExitStatus(1)
	}
}
