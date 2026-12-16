// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package gc

import (
	"cmd/compile/internal/base"
	"cmd/compile/internal/logos/facts"
	"cmd/compile/internal/logos/wasmyield"
	"cmd/internal/bio"
)

func hasGoArchiveFacts(f *facts.Facts) bool {
	if f == nil {
		return false
	}
	if f.CtMethodTable || len(f.AllocFrees) != 0 || len(f.Locks) != 0 {
		return true
	}
	for i := range f.Fns {
		fn := &f.Fns[i]
		if fn.HasAssert || fn.AlwaysNilError || fn.ParamMutated != "" {
			return true
		}
	}
	return false
}

func writeLogosFacts(bout *bio.Writer) {
	f := facts.Current()
	if !base.Logos && !wasmyield.Active() && !hasGoArchiveFacts(f) {
		return
	}
	start := startArchiveEntry(bout)
	bout.Write(facts.Encode(base.Ctxt.Fingerprint, f))
	finishArchiveEntry(bout, start, facts.MemberName)
}
