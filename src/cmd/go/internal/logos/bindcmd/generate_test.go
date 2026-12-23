// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package bindcmd

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"internal/testenv"
	"strings"
	"testing"
)

func checkSource(t *testing.T, imports types.Importer, src string) *types.Package {
	t.Helper()
	testenv.MustHaveGoBuild(t)
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "p.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	conf := types.Config{Importer: imports}
	pkg, err := conf.Check("example.com/p", fset, []*ast.File{f}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return pkg
}

func TestGeneratedBridgeTypeChecks(t *testing.T) {
	const src = `package p

import (
	"context"
	"iter"
)

type ID string

type Node struct {
	ID       ID
	Weight   float32
	Children []Node
	Tags     map[string]uint16
	Raw      []byte
}

func Walk(ctx context.Context, n Node, deep bool) (Node, error) { return n, nil }
func Each(ctx context.Context, n int) iter.Seq2[Node, error]    { return nil }
func Count(n int8) iter.Seq[int64]                              { return nil }
func Reset()                                                    {}
`
	imports := importer.Default()
	bound := checkSource(t, imports, src)
	b, err := generate(bound, "com.example.my_sdk", "logosp")
	if err != nil {
		t.Fatal(err)
	}

	// Type-check the bridge against the package it binds, with the cgo
	// export reduced to nothing.
	bridge, _, ok := strings.Cut(string(b.bridge), "//export LogosBindCall")
	if !ok {
		t.Fatal("bridge exports no entry point")
	}
	_, dispatch, ok := strings.Cut(string(b.bridge), "func main() {}")
	if !ok {
		t.Fatal("bridge has no main function")
	}
	bridge = bridge + "func main() {}\n" + dispatch
	head, tail, ok := strings.Cut(bridge, "import \"C\"")
	if !ok {
		t.Fatal("bridge does not use cgo")
	}
	bridge = head + strings.Replace(tail, "\t\"unsafe\"\n", "", 1)

	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "bridge.go", bridge, 0)
	if err != nil {
		t.Fatal(err)
	}
	conf := types.Config{Importer: sourceImporter{imports, bound}}
	if _, err := conf.Check("main", fset, []*ast.File{f}, nil); err != nil {
		t.Fatalf("%v\n%s", err, bridge)
	}

	bridgeText := string(b.bridge)
	started := strings.Index(bridgeText, "return logosStart(cancel, func(emit func([]byte) bool) {")
	factory := strings.Index(bridgeText, "seq := target.Count(a0)")
	if started < 0 || factory < started {
		t.Errorf("sequence factory runs before its cancellation handle:\n%s", b.bridge)
	}
	if !strings.Contains(string(b.shim), "Java_com_example_my_1sdk_LogosNative_call(") {
		t.Errorf("JNI symbol does not escape the underscore:\n%s", b.shim)
	}
	for _, want := range []string{
		"suspend fun `walk`(`n`: Node, `deep`: Boolean): Node",
		"fun `each`(`n`: Long): Flow<Node>",
		"fun `count`(`n`: Byte): Flow<Long>",
		"data class Node(val `iD`: String, val `weight`: Float, val `children`: List<Node>, val `tags`: Map<String, UShort>, val `raw`: ByteArray)",
	} {
		if !strings.Contains(string(b.kotlin), want) {
			t.Errorf("Kotlin bindings lack %q:\n%s", want, b.kotlin)
		}
	}
}

func TestGeneratedKotlinAvoidsRuntimeNameCollisions(t *testing.T) {
	const src = `package reader

type Writer struct { Value int32 }

func F(w Writer) Writer { return w }
`
	bound := checkSource(t, importer.Default(), src)
	b, err := generate(bound, "com.example", "logosp")
	if err != nil {
		t.Fatal(err)
	}
	kt := string(b.kotlin)
	for _, want := range []string{
		"object Reader {",
		"data class Writer(",
		"internal class LogosWriter",
		"private fun enc0(w: LogosWriter",
	} {
		if !strings.Contains(kt, want) {
			t.Errorf("Kotlin bindings lack %q:\n%s", want, kt)
		}
	}
}

func TestGeneratedKotlinAPIObjectAvoidsDataClassCollision(t *testing.T) {
	const src = `package p

type P struct { Value int32 }

func F(p P) P { return p }
`
	bound := checkSource(t, importer.Default(), src)
	b, err := generate(bound, "com.example", "logosp")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b.kotlin), "object PBindings {") {
		t.Errorf("API object does not avoid the data class:\n%s", b.kotlin)
	}
}

func TestGeneratedKotlinAPIObjectAvoidsRuntimeCollision(t *testing.T) {
	const src = `package logosReader

func F() {}
`
	bound := checkSource(t, importer.Default(), src)
	b, err := generate(bound, "com.example", "logosp")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b.kotlin), "object LogosReaderBindings {") {
		t.Errorf("API object does not avoid the runtime class:\n%s", b.kotlin)
	}
}

func TestGenerateRejectsRuntimeTypeNames(t *testing.T) {
	const src = `package p

type LogosWriter struct { Value int32 }

func F(v LogosWriter) LogosWriter { return v }
`
	bound := checkSource(t, importer.Default(), src)
	if _, err := generate(bound, "com.example", "logosp"); err == nil || !strings.Contains(err.Error(), "reserved by the generated runtime") {
		t.Fatalf("generate error = %v", err)
	}
}

type sourceImporter struct {
	types.Importer
	bound *types.Package
}

func (s sourceImporter) Import(path string) (*types.Package, error) {
	if path == s.bound.Path() {
		return s.bound, nil
	}
	return s.Importer.Import(path)
}

func TestGenerateRejectsUnsupportedExports(t *testing.T) {
	for name, decl := range map[string]string{
		"pointer":       "func F(*int) {}",
		"interface":     "func F() any { return nil }",
		"channel":       "func F(chan int) {}",
		"hidden field":  "type T struct{ n int }\nfunc F(T) {}",
		"two values":    "func F() (int, int) { return 0, 0 }",
		"generic":       "func F[T any](T) {}",
		"nothing bound": "func f() {}",
	} {
		if _, err := generate(checkSource(t, importer.Default(), "package p\n"+decl), "go.p", "logosp"); err == nil {
			t.Errorf("%s: %q was bound", name, decl)
		}
	}
}
