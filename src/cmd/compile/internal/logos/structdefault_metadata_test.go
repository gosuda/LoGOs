// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package logos

import (
	"errors"
	"internal/testenv"
	"os"
	"os/exec"
	"strings"
	"testing"

	"cmd/compile/internal/base"
	"cmd/compile/internal/logos/facts"
	"cmd/compile/internal/syntax"
	"cmd/compile/internal/types2"
	"cmd/internal/goobj"
	"cmd/internal/obj"
)

func TestStructDefaultImportedMetadataConsumer(t *testing.T) {
	const producerPath = "example.com/structdefaultmetadata/producer"
	const malformedFactEnv = "LOGOS_TEST_MALFORMED_STRUCT_DEFAULT_FACT"
	fp := goobj.FingerprintType{1, 2, 3, 4, 5, 6, 7, 8}
	exportData := "export-bytes" + string(fp[:])

	producerSrc := []byte(`package producer
type marker int
type Cfg struct { N int = 7; hidden int = 11; marker }
type Other struct { N int = 9; hidden int = 13; marker }
type Derived Cfg
func LogosDefault_Cfg__N() int { return 99 }
`)
	producerBase := syntax.NewFileBase("producer.lgo")
	producerFile := ejectParse(t, producerBase, producerSrc, syntax.LogosMode)
	producerInfo := newStructDefaultMetadataInfo()
	producerConf := types2.Config{
		Logos:       true,
		LogosUnions: true,
	}
	producerPkg, err := producerConf.Check(producerPath, []*syntax.File{producerFile}, producerInfo)
	if err != nil {
		t.Fatalf("producer check: %v", err)
	}

	plan := facts.FactoryNamePlan(producerInfo, producerPkg)
	symbol, ok := plan["Cfg.N"]
	if !ok || symbol == "" {
		t.Fatalf("producer factory plan for Cfg.N is empty: %v", plan)
	}
	const prefix = "LogosDefault_Cfg__N"
	if symbol != prefix+"__2" {
		t.Fatalf("producer factory for Cfg.N = %q, want collision suffix __2", symbol)
	}
	_, producerEdits := Lower(producerPkg, producerInfo, []*syntax.File{producerFile}, map[*syntax.File][]byte{producerFile: producerSrc})
	producerOut, err := ApplyEdits(producerSrc, producerBase, producerEdits[producerFile])
	if err != nil {
		t.Fatalf("producer lower: %v", err)
	}
	if !strings.Contains(string(producerOut), "func "+symbol+"(") {
		t.Fatalf("producer did not emit factory %q:\n%s", symbol, producerOut)
	}
	otherSymbol := plan["Other.N"]
	if otherSymbol == "" || !strings.Contains(string(producerOut), "func "+otherSymbol+"(") {
		t.Fatalf("producer did not emit Other.N factory %q:\n%s", otherSymbol, producerOut)
	}

	producerPkg, err = new(types2.Config).Check(producerPath, []*syntax.File{producerFile}, nil)
	if err != nil {
		t.Fatalf("lowered producer check: %v", err)
	}
	factory, ok := producerPkg.Scope().Lookup(symbol).(*types2.Func)
	if !ok {
		t.Fatalf("lowered producer scope has no factory %q", symbol)
	}
	cfgObj, ok := producerPkg.Scope().Lookup("Cfg").(*types2.TypeName)
	if !ok {
		t.Fatalf("producer scope has no type Cfg")
	}
	cfgNamed, ok := cfgObj.Type().(*types2.Named)
	if !ok {
		t.Fatalf("producer Cfg is not a named type")
	}
	fieldType := cfgNamed.Underlying().(*types2.Struct).Field(0).Type()
	resultsOf := func(typ types2.Type) *types2.Tuple {
		return types2.NewTuple(types2.NewVar(factory.Pos(), producerPkg, "", typ))
	}
	insertFunc := func(name string, sig *types2.Signature) {
		t.Helper()
		if producerPkg.Scope().Insert(types2.NewFunc(factory.Pos(), producerPkg, name, sig)) != nil {
			t.Fatalf("producer scope already holds %q", name)
		}
	}
	insertFunc(prefix+"__3", types2.NewSignatureType(nil, nil, nil, nil, resultsOf(types2.Typ[types2.String]), false))
	wrongParams := types2.NewTuple(types2.NewParam(syntax.Pos{}, producerPkg, "x", types2.Typ[types2.Int]))
	insertFunc(prefix+"__4", types2.NewSignatureType(nil, nil, nil, wrongParams, resultsOf(fieldType), false))

	const consumerSrc = "package main\nimport producer \"" + producerPath + "\"\nvar _ = producer.Cfg{}\n"
	cfgFact := facts.DefaultFact{Type: "Cfg", Field: "N", Text: "Cfg/" + symbol}

	lowerConsumer := func(t *testing.T, fact facts.DefaultFact, source string) string {
		t.Helper()
		member := facts.Encode(fp, &facts.Facts{Defaults: []facts.DefaultFact{fact}})
		if _, err := facts.Import(producerPath, exportData, member); err != nil {
			t.Fatalf("facts import: %v", err)
		}
		t.Cleanup(func() {
			if _, err := facts.Import(producerPath, exportData, facts.Encode(fp, nil)); err != nil {
				t.Errorf("clearing imported facts: %v", err)
			}
		})
		src := []byte(source)
		consumerBase := syntax.NewFileBase("consumer.lgo")
		consumerFile := ejectParse(t, consumerBase, src, syntax.LogosMode)
		consumerInfo := newStructDefaultMetadataInfo()
		consumerConf := types2.Config{
			Importer:    structDefaultMetadataImporter{producer: producerPkg, path: producerPath},
			Logos:       true,
			LogosUnions: true,
		}
		consumerPkg, err := consumerConf.Check("main", []*syntax.File{consumerFile}, consumerInfo)
		if err != nil {
			t.Fatalf("consumer check: %v", err)
		}
		_, edits := Lower(consumerPkg, consumerInfo, []*syntax.File{consumerFile}, map[*syntax.File][]byte{consumerFile: src})
		out, err := ApplyEdits(src, consumerBase, edits[consumerFile])
		if err != nil {
			t.Fatalf("consumer lower: %v", err)
		}
		return string(out)
	}

	if factText, ok := os.LookupEnv(malformedFactEnv); ok {
		base.Ctxt = new(obj.Link)
		base.Debug.Panic = 1
		cfgFact.Field, cfgFact.Text, _ = strings.Cut(factText, "=")
		out := lowerConsumer(t, cfgFact, consumerSrc)
		t.Fatalf("malformed metadata %q lowered successfully:\n%s", factText, out)
	}

	t.Run("valid producer factory", func(t *testing.T) {
		out := lowerConsumer(t, cfgFact, consumerSrc)
		if !strings.Contains(out, symbol+"()") {
			t.Fatalf("valid imported default did not call the factory:\n%s", out)
		}
	})

	t.Run("valid producer factory without a collision", func(t *testing.T) {
		src := strings.Replace(consumerSrc, "producer.Cfg{}", "producer.Other{}", 1)
		fact := facts.DefaultFact{Type: "Other", Field: "N", Text: "Other/" + otherSymbol}
		out := lowerConsumer(t, fact, src)
		if !strings.Contains(out, otherSymbol+"()") {
			t.Fatalf("valid imported default did not call the factory:\n%s", out)
		}
	})

	t.Run("shadowed dot import on derived type", func(t *testing.T) {
		src := "package main\nimport . \"" + producerPath + "\"\nfunc read() int {\n\t" + symbol + " := 0\n\treturn Derived{}.N + " + symbol + "\n}\n"
		fact := facts.DefaultFact{Type: "Derived", Field: "N", Text: "Cfg/" + symbol}
		out := lowerConsumer(t, fact, src)
		if !strings.Contains(out, "."+symbol+"()") {
			t.Fatalf("derived default did not qualify the shadowed factory:\n%s", out)
		}
		file := ejectParse(t, syntax.NewFileBase("consumer.go"), []byte(out), 0)
		conf := types2.Config{Importer: structDefaultMetadataImporter{producer: producerPkg, path: producerPath}}
		if _, err := conf.Check("main", []*syntax.File{file}, nil); err != nil {
			t.Fatalf("lowered consumer check: %v\n%s", err, out)
		}
	})

	const invalid = "invalid field default factory metadata"
	const incompatible = "incompatible field default factory signature"
	testName := t.Name()
	for _, tc := range []struct{ name, field, text, diagnostic string }{
		{"missing slash", "N", "justasymbol", invalid},
		{"invalid owner", "N", "9bad/" + symbol, invalid},
		{"unrelated owner with identical fields", "N", "Other/" + otherSymbol, invalid},
		{"invalid symbol", "N", "Cfg/not-a-factory!", invalid},
		{"injected call", "N", "Cfg/" + symbol + "()", invalid},
		{"injected call with arguments", "N", "Cfg/" + symbol + "(7); drop()", invalid},
		{"user function with factory signature", "N", "Cfg/" + prefix, invalid},
		{"private field with another field's factory", "hidden", "Cfg/" + symbol, invalid},
		{"wrong result type", "N", "Cfg/" + prefix + "__3", incompatible},
		{"unexpected parameter", "N", "Cfg/" + prefix + "__4", incompatible},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := testenv.Command(t, testenv.Executable(t), "-test.run=^"+testName+"$")
			testenv.CleanCmdEnv(cmd)
			cmd.Env = append(cmd.Env, malformedFactEnv+"="+tc.field+"="+tc.text)
			out, err := cmd.CombinedOutput()
			if exit, ok := errors.AsType[*exec.ExitError](err); !ok || exit.ExitCode() != 2 {
				t.Fatalf("malformed metadata %q: want exit status 2, got %v\n%s", tc.text, err, out)
			}
			want := "consumer.lgo:3:21: logos: " + tc.diagnostic + " for " + tc.field
			if got := strings.TrimSpace(string(out)); got != want {
				t.Fatalf("malformed metadata %q: want diagnostic %q, got %q", tc.text, want, got)
			}
		})
	}
}

func newStructDefaultMetadataInfo() *types2.Info {
	return &types2.Info{
		Types:      make(map[syntax.Expr]types2.TypeAndValue),
		Instances:  make(map[*syntax.Name]types2.Instance),
		Defs:       make(map[*syntax.Name]types2.Object),
		Uses:       make(map[*syntax.Name]types2.Object),
		Implicits:  make(map[syntax.Node]types2.Object),
		Selections: make(map[*syntax.SelectorExpr]*types2.Selection),
		Scopes:     make(map[syntax.Node]*types2.Scope),
	}
}

type structDefaultMetadataImporter struct {
	producer *types2.Package
	path     string
}

func (m structDefaultMetadataImporter) Import(path string) (*types2.Package, error) {
	return m.ImportFrom(path, "", 0)
}

func (m structDefaultMetadataImporter) ImportFrom(path, _ string, _ types2.ImportMode) (*types2.Package, error) {
	if path == m.path {
		return m.producer, nil
	}
	return nil, errors.New("unexpected import " + path)
}
