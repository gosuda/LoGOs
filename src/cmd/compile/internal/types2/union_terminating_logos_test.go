// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package types2

import (
	"cmd/compile/internal/syntax"
	"strings"
	"testing"
)

func TestLogosNestedExhaustiveUnionSwitchTermination(t *testing.T) {
	const depth = 64
	const prelude = "package p\ntype U interface { int | string }\nfunc f(x U) int {\n"
	const nested = "switch x.(type) {\ncase int:\n"
	const otherCases = "case string, nil:\nreturn 0\n}\n"
	src := prelude + strings.Repeat(nested, depth) + "return 1\n" + strings.Repeat(otherCases, depth) + "}\n"
	file, err := syntax.Parse(syntax.NewFileBase("nested_union.lgo"), strings.NewReader(src), nil, nil, syntax.LogosMode)
	if err != nil {
		t.Fatal(err)
	}
	conf := Config{GoVersion: "go1.27", Logos: true}
	if _, err := conf.Check("p", []*syntax.File{file}, nil); err != nil {
		t.Fatalf("T-203.1: %d nested exhaustive switches with terminating clauses: %v", depth, err)
	}
}
