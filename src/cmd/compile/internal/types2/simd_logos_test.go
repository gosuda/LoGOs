// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package types2_test

import (
	"cmd/compile/internal/syntax"
	"cmd/compile/internal/types2"
	"strings"
	"testing"
)

func TestLogosSIMDWordLanes(t *testing.T) {
	for _, arch := range []string{"386", "amd64"} {
		for _, word := range []string{"int", "uint", "uintptr"} {
			t.Run(arch+"/"+word, func(t *testing.T) {
				checkSIMDWordLanes(t, arch, word)
			})
		}
	}
}

func checkSIMDWordLanes(t *testing.T, arch, word string) {
	conf := types2.Config{Logos: true, Sizes: types2.SizesFor("gc", arch)}
	for _, expr := range []string{"a + a", "a.sum()"} {
		if err := checkSIMDExpr(t, &conf, "[8]"+word, expr); err != nil {
			t.Errorf("%s %s: %v", "[8]"+word, expr, err)
		}
		typ := "[16]" + word
		err := checkSIMDExpr(t, &conf, typ, expr)
		if err == nil || !strings.Contains(err.Error(), "[correctness::simd_array_too_large] "+typ+" is 128 bytes") {
			t.Errorf("%s %s: want 128-byte SIMD size error, got %v", typ, expr, err)
		}
	}
}

func checkSIMDExpr(t *testing.T, conf *types2.Config, typ, expr string) error {
	src := "package p; func f(a " + typ + ") { _ = " + expr + " }"
	file, err := syntax.Parse(syntax.NewFileBase("word.lgo"), strings.NewReader(src), nil, nil, syntax.LogosMode)
	if err != nil {
		t.Fatal(err)
	}
	_, err = conf.Check("p", []*syntax.File{file}, nil)
	return err
}
