// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package logosparse checks LoGOs syntax for tools outside the compiler.
package logosparse

import (
	"bytes"
	"cmd/compile/internal/syntax"
)

func Valid(name string, src []byte) bool {
	_, err := syntax.Parse(syntax.NewFileBase(name), bytes.NewReader(src), nil, nil, syntax.LogosMode|syntax.CheckBranches)
	return err == nil
}
