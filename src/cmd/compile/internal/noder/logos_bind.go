// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package noder

import (
	"cmd/compile/internal/base"
	"cmd/compile/internal/logos"
	"cmd/compile/internal/types2"
	"cmd/internal/src"
)

func logosBindBegin(pkg *types2.Package, isLogos bool) {
	if base.LogosMode != "bind" {
		return
	}
	if base.LogosBindOut == "" {
		base.ErrorfAt(src.NoXPos, 0, "logos: -logos.mode=bind needs -logos.bindout=FILE")
		base.ErrorExit()
	}
	base.ExitIfErrors()
	if err := logos.WriteBindSchema(pkg, isLogos, base.LogosBindOut); err != nil {
		base.ErrorfAt(src.NoXPos, 0, "logos: %v", err)
		base.ErrorExit()
	}
	base.FlushErrors()
	base.Exit(0)
}
