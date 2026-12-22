// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package logos

import (
	"cmd/compile/internal/syntax"
	"testing"
)

func TestLowerOptExprSkipsLoweredSubtrees(t *testing.T) {
	fl := fileLower{optExprMemo: make(map[syntax.Expr]syntax.Expr)}
	leaf := &syntax.BasicLit{Value: "1"}
	inner := &syntax.ParenExpr{X: leaf}
	outer := &syntax.ParenExpr{X: inner}
	firstVisit := &syntax.BasicLit{Value: "3"}
	fl.optExprMemo[leaf] = firstVisit
	fl.lowerOptExpr(outer)
	if inner.X != firstVisit {
		t.Fatal("first traversal lost the lowered leaf")
	}

	secondVisit := &syntax.BasicLit{Value: "2"}
	fl.optExprMemo[firstVisit] = secondVisit
	fl.lowerOptFields(outer, "")
	if inner.X != firstVisit {
		t.Fatal("lowering the parent fields descended into an already lowered subtree")
	}
}
