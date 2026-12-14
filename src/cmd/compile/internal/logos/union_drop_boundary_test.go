// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package logos

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"

	"cmd/compile/internal/syntax"
	"cmd/compile/internal/types2"
	"cmd/internal/logos/editmap"
)

func TestUnionDefaultSurvivesDroppedFinalCase(t *testing.T) {
	const src = "package p\nfunc f(x any) int {\n\tswitch x.(type) {\n\tcase int:\n\t\treturn 1\n\tcase int:\n\t\treturn 2\n\t}\n}\n"
	posBase := syntax.NewFileBase("dropped.lgo")
	file, err := syntax.Parse(posBase, strings.NewReader(src), nil, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	sw := file.DeclList[0].(*syntax.FuncDecl).Body.List[0].(*syntax.SwitchStmt)
	info := &types2.Info{
		Types: map[syntax.Expr]types2.TypeAndValue{
			sw.Body[0].Cases: {Type: types2.Typ[types2.Int]},
			sw.Body[1].Cases: {Type: types2.Typ[types2.Int]},
		},
		LogosUnionTerminating: map[*syntax.SwitchStmt]bool{sw: true},
	}
	data := []byte(src)
	fl := &fileLower{
		pkg: &packageLower{info: info}, src: data, srcMap: origBuf(data),
		orig: len(data), start: editmap.LineStarts(data), base: posBase, baseName: "dropped.lgo",
	}
	fl.expandSwitchStmt(sw, sw.Tag.(*syntax.TypeSwitchGuard))
	out, err := ApplyEdits(data, posBase, editsOf(data, posBase, fl.splices))
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := parser.ParseFile(token.NewFileSet(), "dropped.go", out, 0)
	if err != nil {
		t.Fatal(err)
	}
	parsedSwitch := parsed.Decls[0].(*ast.FuncDecl).Body.List[0].(*ast.TypeSwitchStmt)
	if len(parsedSwitch.Body.List) != 2 || parsedSwitch.Body.List[1].(*ast.CaseClause).List != nil {
		t.Fatalf("after deleting the last case, ejected Go must retain the synthesized default:\n%s", out)
	}
}
