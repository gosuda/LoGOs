// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package facts

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"cmd/compile/internal/syntax"
	"cmd/compile/internal/types2"
)

func BenchmarkWriteDefaults(b *testing.B) {
	for _, count := range []int{128, 512} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			var src strings.Builder
			var want []DefaultFact
			src.WriteString("package p\n")
			for i := range count {
				name := fmt.Sprintf("Box%03d", i)
				fmt.Fprintf(&src, "type %s struct {\n", name)
				for j := range 4 {
					field := fmt.Sprintf("F%d", j)
					fmt.Fprintf(&src, "%s int = %d\n", field, j)
					want = append(want, DefaultFact{Type: name, Field: field, Text: name + "/LogosDefault_" + name + "__" + field})
				}
				fmt.Fprintf(&src, "}\ntype A%s = %s\ntype Z%s = %s\n", name, name, name, name)
			}
			file, err := syntax.Parse(syntax.NewFileBase("defaults.lgo"), strings.NewReader(src.String()), nil, nil, syntax.LogosMode)
			if err != nil {
				b.Fatal(err)
			}
			info := new(types2.Info)
			conf := types2.Config{Logos: true}
			pkg, err := conf.Check("p", []*syntax.File{file}, info)
			if err != nil {
				b.Fatal(err)
			}
			var out Facts
			b.ReportAllocs()
			for b.Loop() {
				out = Facts{}
				writeDefaults(pkg, info, &out)
			}
			if !slices.Equal(out.Defaults, want) {
				b.Fatal("exported defaults differ from canonical field order or contents")
			}
		})
	}
}
