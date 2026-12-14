// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package logos

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"cmd/compile/internal/logos/facts"
	"cmd/compile/internal/syntax"
	"cmd/compile/internal/types2"
	"cmd/internal/logos/editmap"
)

func defaultBenchFile(b *testing.B, filename, source string) fileLower {
	b.Helper()
	src := []byte(source)
	base := syntax.NewFileBase(filename)
	file, err := syntax.Parse(base, bytes.NewReader(src), nil, nil, syntax.LogosMode)
	if err != nil {
		b.Fatal(err)
	}
	return fileLower{file: file, base: base, src: src, srcMap: origBuf(src), orig: len(src), start: editmap.LineStarts(src)}
}

func defaultBenchPackage(b *testing.B, files []*syntax.File, importer types2.Importer) packageLower {
	b.Helper()
	info := newStructDefaultMetadataInfo()
	info.Types = nil
	info.StoreTypesInSyntax = true
	conf := types2.Config{Logos: true, Importer: importer}
	pkg, err := conf.Check(files[0].PkgName.Value, files, info)
	if err != nil {
		b.Fatal(err)
	}
	return packageLower{info: info, tpkg: pkg, files: files}
}

func BenchmarkImportedDefaults(b *testing.B) {
	var src strings.Builder
	src.WriteString("package producer\ntype Box[T ~int] struct {\n")
	for i := range 31 {
		fmt.Fprintf(&src, "F%d T = %d\n", i, i)
	}
	src.WriteString("hidden T = 31\n}\n")
	producer := defaultBenchFile(b, "producer.lgo", src.String())
	files := []*syntax.File{producer.file}
	checked := defaultBenchPackage(b, files, nil)
	producer.pkg = &checked
	producer.lowerStructDefaults()
	producer.file.DeclList = append(producer.file.DeclList, producer.constDecls...)
	pkg, err := new(types2.Config).Check("producer", files, nil)
	if err != nil {
		b.Fatal(err)
	}
	box := pkg.Scope().Lookup("Box").Type().(*types2.Named)
	var defaults types2.LogosCtNamedTypeDefaults
	st := box.Underlying().(*types2.Struct)
	for i := range st.NumFields() {
		field := st.Field(i)
		name := facts.DefaultFactoryName("Box", field.Name())
		fn := pkg.Scope().Lookup(name).(*types2.Func)
		defaults.Fields = append(defaults.Fields, types2.LogosCtNamedDefault{Field: field.Name(), Factory: fn})
	}
	consumer := defaultBenchFile(b, "consumer.lgo", "package p\nimport \"producer\"\n"+strings.Repeat("var _ = producer.Box[int]{}\n", 128))
	input := defaultBenchPackage(b, []*syntax.File{consumer.file}, structDefaultMetadataImporter{producer: pkg, path: "producer"})
	input.info.LogosCtImportNamedDefaults = func(named *types2.Named) types2.LogosCtNamedTypeDefaults {
		if named == box {
			return defaults
		}
		return types2.LogosCtNamedTypeDefaults{}
	}
	var literals []*syntax.CompositeLit
	for _, decl := range consumer.file.DeclList {
		if v, ok := decl.(*syntax.VarDecl); ok {
			literals = append(literals, v.Values.(*syntax.CompositeLit))
		}
	}
	if len(literals) != 128 {
		b.Fatalf("got %d imported literals", len(literals))
	}
	b.ReportAllocs()
	for b.Loop() {
		pl, fl := input, consumer
		fl.pkg = &pl
		wraps := make(map[syntax.Expr]syntax.Expr)
		for _, lit := range literals {
			fl.fillStructDefaults(lit, wraps)
			if lit.NKeys != 31 || wraps[lit] == nil {
				b.Fatalf("got %d public defaults, private helper present: %t", lit.NKeys, wraps[lit] != nil)
			}
			lit.ElemList, lit.NKeys = nil, 0
		}
	}
}

func BenchmarkDefaultFiles(b *testing.B) {
	for _, count := range []int{8, 64} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			files := make([]*syntax.File, count)
			inputs := make([]fileLower, count)
			fields := make([]syntax.Expr, count)
			zeros := make([]syntax.Expr, count)
			for i := range count {
				var src strings.Builder
				fmt.Fprintf(&src, "package p\ntype Box%d struct { V struct { N int = 7 } }\nvar Z%d = int{}\n", i, i)
				for j := range 98 {
					fmt.Fprintf(&src, "const C%d_%d = %d\n", i, j, j)
				}
				inputs[i] = defaultBenchFile(b, fmt.Sprintf("file%d.lgo", i), src.String())
				files[i] = inputs[i].file
				outer := files[i].DeclList[0].(*syntax.TypeDecl).Type.(*syntax.StructType)
				fields[i] = outer.FieldList[0].Type.(*syntax.StructType).FieldList[0].Type
				zeros[i] = files[i].DeclList[1].(*syntax.VarDecl).Values
			}
			input := defaultBenchPackage(b, files, nil)
			if len(input.info.LogosZeroLit) != count || len(input.info.LogosFieldDefaults) != count {
				b.Fatal("expected a zero literal and a default in each file")
			}
			b.ReportAllocs()
			for b.Loop() {
				pl := input
				for i, fl := range inputs {
					fl.pkg = &pl
					fl.wrapSpan = make(map[syntax.Expr]span)
					fl.lowerStructDefaults()
					outer := fl.file.DeclList[0].(*syntax.TypeDecl).Type.(*syntax.StructType)
					field := outer.FieldList[0].Type.(*syntax.StructType).FieldList[0]
					v := fl.file.DeclList[1].(*syntax.VarDecl)
					if field.Type == fields[i] || v.Values == zeros[i] {
						b.Fatal("default or zero literal was not lowered")
					}
					field.Type, v.Values = fields[i], zeros[i]
				}
			}
		})
	}
}

func BenchmarkNoDefaults(b *testing.B) {
	var src strings.Builder
	src.WriteString("package p\n")
	for i := range 500 {
		fmt.Fprintf(&src, "type Box%d[T any, _ comparable] struct { V T }\n", i)
	}
	file := defaultBenchFile(b, "plain.lgo", src.String())
	input := defaultBenchPackage(b, []*syntax.File{file.file}, nil)
	b.ReportAllocs()
	for b.Loop() {
		pl, fl := input, file
		fl.pkg = &pl
		fl.lowerStructDefaults()
		if fl.changed || len(fl.constDecls) != 0 {
			b.Fatal("unexpected default lowering")
		}
	}
}

func BenchmarkDefaultScope(b *testing.B) {
	var src strings.Builder
	src.WriteString("package p\ntype Cfg struct {\n")
	for i := range 16 {
		fmt.Fprintf(&src, "F%d int = %d\n", i, i)
	}
	src.WriteString("}\n")
	for i := range 256 {
		param := ""
		if i%2 == 0 {
			param = "LogosDefault_Cfg__F0 int"
		}
		fmt.Fprintf(&src, "func f%d(%s) Cfg { return Cfg{} }\n", i, param)
	}
	file := defaultBenchFile(b, "scopes.lgo", src.String())
	input := defaultBenchPackage(b, []*syntax.File{file.file}, nil)
	var literals []*syntax.CompositeLit
	syntax.Inspect(file.file, func(n syntax.Node) bool {
		if lit, ok := n.(*syntax.CompositeLit); ok {
			literals = append(literals, lit)
		}
		return true
	})
	if len(literals) != 256 {
		b.Fatalf("got %d local literals", len(literals))
	}
	want := [2]string{"_logos_default_LogosDefault_Cfg__F0()", "LogosDefault_Cfg__F0()"}
	b.ReportAllocs()
	for b.Loop() {
		pl, fl := input, file
		fl.pkg = &pl
		for i, lit := range literals {
			missing, _ := fl.missingDefaults(lit, false)
			if len(missing) != 16 || missing[0].text != want[i%2] {
				b.Fatalf("wrong factory at literal %d: %v", i, missing)
			}
		}
	}
}
