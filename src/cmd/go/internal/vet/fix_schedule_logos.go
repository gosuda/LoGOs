// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package vet

import (
	"context"
	"slices"

	"cmd/go/internal/base"
	"cmd/go/internal/cache"
	"cmd/go/internal/cfg"
	"cmd/go/internal/load"
	"cmd/go/internal/modload"
	"cmd/go/internal/work"
)

type logosVetSchedule struct {
	fix        bool
	buildCache cache.Cache
}

func prepareLogosVet(ctx context.Context, ld *modload.Loader, cmd *base.Command, pkgs []*load.Package) (*work.Builder, logosVetSchedule) {
	vetLogos := cfg.Logos
	s := logosVetSchedule{fix: vetLogos && cmd.Name() == "fix"}
	if vetLogos && !s.fix {
		if first := slices.IndexFunc(pkgs, isLogosProductionPackage); first >= 0 {
			s.buildCache = cache.Default()
			compileLogosProduction(ctx, ld, pkgs[first:])
			if base.GetExitStatus() != 0 {
				closeVetCache(s.buildCache)
				return nil, logosVetSchedule{}
			}
		}
	}
	b := work.NewBuilder("", ld.VendorDirOrEmpty)
	b.VetLogos = vetLogos
	return b, s
}

func (s logosVetSchedule) addProduction(p *load.Package, add func(*load.Package)) *load.Package {
	if !s.fix || !isLogosProductionPackage(p) {
		return nil
	}
	add(p)
	return p
}

func addLogosTestVariant(production, ptest *load.Package, add func(*load.Package)) {
	if ptest != production {
		add(ptest)
	}
}

func (s logosVetSchedule) do(ctx context.Context, b *work.Builder, root *work.Action) {
	if s.buildCache == nil {
		b.Do(ctx, root)
		return
	}
	b.DoWithOpenCache(ctx, root)
	closeVetCache(s.buildCache)
}
