// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package bindcmd

import (
	"bytes"
	"fmt"
	"go/types"
	"internal/testenv"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestParseLogosFactsSkipsLengthPrefixedBodies(t *testing.T) {
	const fakeConstFnBody = "func Hidden() {\nopt Fake P0\nlang go\nunionbare Fake\n}"
	const fakeDefaultBody = "\"opt Fake P1\\nlang go\""
	const fakeJSONBody = "custom_key\nopt Fake P2"
	const fakeMapBody = "map[string]int{\"opt\": 1}"

	var raw strings.Builder
	raw.WriteString("logos-facts v3\n")
	raw.WriteString("pkg example.com/demo\n")
	raw.WriteString("opt Lookup R0\n")
	raw.WriteString("opt (*Store).Find P1\n")
	fmt.Fprintf(&raw, "constfn Eval %d\n%s\n", len(fakeConstFnBody), fakeConstFnBody)
	fmt.Fprintf(&raw, "default Config 0 %d\n%s\n", len(fakeDefaultBody), fakeDefaultBody)
	fmt.Fprintf(&raw, "jsonkey Config FName %d\n%s\n", len(fakeJSONBody), fakeJSONBody)
	fmt.Fprintf(&raw, "constmap Table %d\n%s\n", len(fakeMapBody), fakeMapBody)
	raw.WriteString("unionmember Outcome 1 example.com/demo.Failure\n")
	raw.WriteString("unionmember Outcome 0 example.com/demo.Ready\n")
	raw.WriteString("unionbare Scalar\n")

	pf, err := parseLogosFacts([]byte(raw.String()), false)
	if err != nil {
		t.Fatalf("parseLogosFacts: %v", err)
	}
	if !pf.isLogos {
		t.Fatalf("expected pf.isLogos = true, got false")
	}
	if !pf.hasOpt("Lookup", "R0") || !pf.hasOpt("(*Store).Find", "P1") {
		t.Fatalf("missing expected opt facts: %+v", pf.opts)
	}
	if pf.hasOpt("Fake", "P0") || pf.hasOpt("Fake", "P1") || pf.hasOpt("Fake", "P2") {
		t.Fatalf("payload lines leaked into opt facts: %+v", pf.opts)
	}
	if !pf.bareUnions["Scalar"] || pf.bareUnions["Fake"] {
		t.Fatalf("unexpected bareUnions: %+v", pf.bareUnions)
	}
	gotMembers := pf.unions["Outcome"]
	if len(gotMembers) != 2 || gotMembers[0] != "example.com/demo.Ready" || gotMembers[1] != "example.com/demo.Failure" {
		t.Fatalf("unionmember order = %v, want [Ready Failure]", gotMembers)
	}

	goRaw := "logos-facts v3\npkg example.com/plain\nlang go\nopt Lookup R0\n"
	goPF, err := parseLogosFacts([]byte(goRaw), false)
	if err != nil {
		t.Fatalf("parseLogosFacts(lang go): %v", err)
	}
	if goPF.isLogos || goPF.hasOpt("Lookup", "R0") {
		t.Fatalf("lang go package treated as LoGOs: %+v", goPF)
	}

	if _, err := parseLogosFacts([]byte("logos-facts v3\npkg p\nconstfn F 999\nabc\n"), true); err == nil {
		t.Fatal("expected error for truncated length-prefixed __.LOGOS payload")
	}
	if _, err := parseLogosFacts([]byte("logos-facts v3\npkg p\nunionmember U nope p.A\n"), true); err == nil {
		t.Fatal("expected error for non-integer unionmember index")
	}
}

func TestReadArchiveMember(t *testing.T) {
	dir := t.TempDir()
	arPath := filepath.Join(dir, "pkg.a")

	writeMember := func(buf *bytes.Buffer, name string, payload []byte) {
		hdr := make([]byte, arHeaderSize)
		for i := range hdr {
			hdr[i] = ' '
		}
		copy(hdr[:16], name)
		copy(hdr[48:58], fmt.Sprintf("%d", len(payload)))
		hdr[58] = '`'
		hdr[59] = '\n'
		buf.Write(hdr)
		buf.Write(payload)
		if len(payload)%2 == 1 {
			buf.WriteByte('\n')
		}
	}

	var ar bytes.Buffer
	ar.WriteString(arMagic)
	writeMember(&ar, "__.PKGDEF", []byte("odd"))
	want := []byte("logos-facts v3\npkg example.com/p\n")
	writeMember(&ar, "__.LOGOS/", want)
	if err := os.WriteFile(arPath, ar.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	got, ok, err := readArchiveMember(arPath, logosMemberName)
	if err != nil || !ok || !bytes.Equal(got, want) {
		t.Fatalf("readArchiveMember = (%q, %v, %v), want (%q, true, nil)", got, ok, err, want)
	}
	if _, ok, err := readArchiveMember(arPath, "MISSING"); err != nil || ok {
		t.Fatalf("readArchiveMember(MISSING) = (%v, %v), want (false, nil)", ok, err)
	}

	badPath := filepath.Join(dir, "not-ar.bin")
	if err := os.WriteFile(badPath, []byte("not an archive"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := readArchiveMember(badPath, logosMemberName); err != nil || ok {
		t.Fatalf("readArchiveMember(non-ar) = (%v, %v), want (false, nil)", ok, err)
	}
}

func withTestToolchain(t *testing.T, dir string) {
	t.Helper()
	goTool := testenv.GoToolPath(t)
	prevExe := toolchainExe
	toolchainExe = func() (string, error) { return goTool, nil }
	t.Cleanup(func() { toolchainExe = prevExe })

	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(wd) })

	t.Setenv("GOWORK", "off")
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOTOOLCHAIN", "local")
	t.Setenv("GOENV", "off")
}

func writeTestFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLoadAndBuildSchemaLogosVsPlainGo(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping compiler export test in -short mode")
	}
	lgoDir := t.TempDir()
	writeTestFiles(t, lgoDir, map[string]string{
		"go.mod":     "module example.com/vault\n\ngo 1.27\n",
		"logos.toml": "[build]\ncgo = \"forbid\"\n",
		"vault.lgo": `package vault

import (
	"context"
	"errors"
	"iter"
)

type Ready struct{}

type Point struct {
	X int32
	Y float64
}

type Failure struct {
	Code   int32
	Detail string
}

type Outcome interface {
	Ready | Failure | *Cursor
}

type OptTag = string?

type Store struct {
	prefix string
}

func OpenStore(prefix string, seed int64?, tag OptTag) (*Store, error) {
	if prefix == "" {
		return &Store{}, errors.New("empty prefix")
	}
	_ = seed
	_ = tag
	return &Store{prefix: prefix}, nil
}

func FindStore(ok bool) *Store? {
	if !ok {
		return nil
	}
	return &Store{prefix: "found"}
}

func (s *Store) Snapshot(pts []Point, meta map[string]uint32, raw []byte) Outcome? {
	_ = pts
	_ = meta
	_ = raw
	if s.prefix == "none" {
		return nil
	}
	return Outcome(Ready{})
}

func (s *Store) OpenCursor() *Cursor {
	return &Cursor{name: s.prefix}
}

func (s *Store) Close() {}

type Cursor struct {
	name string
}

func (c *Cursor) Fetch(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return c.name, nil
}

func (c *Cursor) Close() error { return nil }

func Count(n int) iter.Seq[int64] {
	for i := range n {
		yield int64(i)
	}
}

func Watch(ctx context.Context, n int) iter.Seq2[Outcome, error] {
	_ = ctx
	for range n {
		yield Outcome(Ready{}), nil
	}
}
`,
	})

	withTestToolchain(t, lgoDir)
	for _, sl := range []sliceSpec{androidSlices["arm64-v8a"], iosSlices["ios-arm64"]} {
		loaded, err := loadSlice(t.Context(), ".", sl)
		if err != nil {
			t.Fatalf("loadSlice(%s): %v", sl.name, err)
		}
		hasBoot, hasFileTS := false, false
		for _, cat := range loaded.privacy {
			if cat.apiType == "NSPrivacyAccessedAPICategorySystemBootTime" && cat.reason == "35F9.1" {
				hasBoot = true
			}
			if cat.apiType == "NSPrivacyAccessedAPICategoryFileTimestamp" && cat.reason == "C617.1" {
				hasFileTS = true
			}
		}
		if !hasBoot || !hasFileTS {
			t.Fatalf("%s expected transitive boot+filetimestamp privacy categories, got %+v", sl.name, loaded.privacy)
		}

		schema, err := buildSchema(loaded)
		if err != nil {
			t.Fatalf("buildSchema(%s): %v", sl.name, err)
		}
		if !schema.HasAsync || !schema.HasStream || !schema.HasHandles {
			t.Fatalf("unexpected capability flags: async=%v stream=%v handles=%v", schema.HasAsync, schema.HasStream, schema.HasHandles)
		}
		if len(schema.Handles) != 2 {
			t.Fatalf("handles = %d, want 2 (Store and transitively discovered Cursor)", len(schema.Handles))
		}

		opsByName := map[string]*Op{}
		for _, op := range schema.AllOps {
			key := op.GoName
			if op.Recv != nil {
				key = op.Recv.Name + "." + op.GoName
			}
			opsByName[key] = op
		}

		openOp := opsByName["OpenStore"]
		if openOp == nil || openOp.Result == nil || openOp.Result.Kind != KindHandle {
			t.Fatalf("OpenStore result = %+v, want non-nil KindHandle in .lgo", openOp)
		}
		if openOp.Params[1].Type.Kind != KindOption || openOp.Params[1].Type.OptRepr != OptStruct {
			t.Fatalf("OpenStore seed param = %+v, want KindOption(OptStruct)", openOp.Params[1].Type)
		}
		if openOp.Params[2].Type.Kind != KindOption || openOp.Params[2].Type.OptRepr != OptStruct {
			t.Fatalf("OpenStore alias OptTag param = %+v, want KindOption(OptStruct)", openOp.Params[2].Type)
		}

		findOp := opsByName["FindStore"]
		if findOp == nil || findOp.Result == nil || findOp.Result.Kind != KindOption || findOp.Result.OptRepr != OptNil || findOp.Result.Elem.Kind != KindHandle {
			t.Fatalf("FindStore result = %+v, want KindOption(OptNil -> KindHandle)", findOp)
		}

		snapOp := opsByName["Store.Snapshot"]
		if snapOp == nil || snapOp.Result == nil || snapOp.Result.Kind != KindOption || snapOp.Result.OptRepr != OptNil || snapOp.Result.Elem.Kind != KindUnion {
			t.Fatalf("Store.Snapshot result = %+v, want KindOption(OptNil -> KindUnion)", snapOp)
		}

		fetchOp := opsByName["Cursor.Fetch"]
		if fetchOp == nil || !fetchOp.WithContext || !fetchOp.WithError {
			t.Fatalf("Cursor.Fetch = %+v, want WithContext && WithError", fetchOp)
		}

		handlesByName := map[string]*HandleDef{}
		for _, h := range schema.Handles {
			handlesByName[h.Name] = h
		}
		if handlesByName["Store"].CloseMode != CloseVoid {
			t.Fatalf("Store.CloseMode = %v, want CloseVoid", handlesByName["Store"].CloseMode)
		}
		if handlesByName["Cursor"].CloseMode != CloseError {
			t.Fatalf("Cursor.CloseMode = %v, want CloseError", handlesByName["Cursor"].CloseMode)
		}
	}

	pureDir := t.TempDir()
	writeTestFiles(t, pureDir, map[string]string{
		"go.mod":  "module example.com/pure\n\ngo 1.27\n",
		"pure.go": "package pure\n\nfunc Add(a int64, b int64) int64 { return a + b }\n",
	})
	withTestToolchain(t, pureDir)
	loadedPure, err := loadSlice(t.Context(), ".", iosSlices["ios-arm64"])
	if err != nil {
		t.Fatalf("loadSlice(pure): %v", err)
	}
	for _, cat := range loadedPure.privacy {
		if cat.apiType == "NSPrivacyAccessedAPICategoryFileTimestamp" {
			t.Fatalf("pure package without os/time unexpectedly reported FileTimestamp: %+v", loadedPure.privacy)
		}
	}

	// Plain .go packages have no static non-nil pointer proof, so *Counter maps to
	// nullable Counter?, while rt.Option[*Counter] maps to a single Counter? layer.
	goDir := t.TempDir()
	writeTestFiles(t, goDir, map[string]string{
		"go.mod": "module example.com/plain\n\ngo 1.27\n",
		"plain.go": `package plain

import (
	"logos/rt"
	"os"
)

type Counter struct{ n int }

func NewCounter() *Counter {
	_ = os.TempDir()
	return &Counter{n: 1}
}

func MaybeCounter(c rt.Option[*Counter]) *Counter {
	if c.Present {
		return c.Value
	}
	return nil
}
`,
	})
	withTestToolchain(t, goDir)
	loadedGo, err := loadSlice(t.Context(), ".", sliceSpec{name: "host", goos: runtime.GOOS, goarch: runtime.GOARCH})
	if err != nil {
		t.Fatalf("loadSlice(plain .go): %v", err)
	}
	hasFileTS := false
	for _, cat := range loadedGo.privacy {
		if cat.apiType == "NSPrivacyAccessedAPICategoryFileTimestamp" && cat.reason == "C617.1" {
			hasFileTS = true
		}
	}
	if !hasFileTS {
		t.Fatalf("expected os import to record FileTimestamp privacy category, got %+v", loadedGo.privacy)
	}
	goSchema, err := buildSchema(loadedGo)
	if err != nil {
		t.Fatalf("buildSchema(plain .go): %v", err)
	}
	for _, op := range goSchema.Funcs {
		if op.Result.Kind != KindOption || op.Result.OptRepr != OptNil || op.Result.Elem.Kind != KindHandle {
			t.Fatalf("%s result in plain .go = %+v, want single OptNil handle", op.GoName, op.Result)
		}
		if op.GoName == "MaybeCounter" {
			p0 := op.Params[0].Type
			if p0.Kind != KindOption || p0.OptRepr != OptStruct || p0.Elem.Kind != KindHandle {
				t.Fatalf("MaybeCounter param = %+v, want single OptStruct handle", p0)
			}
		}
	}
}

func TestBuildSchemaRejectsRecursiveDefinedOption(t *testing.T) {
	pkgPath := "example.com/recursiveopt"
	pkg := types.NewPackage(pkgPath, "recursiveopt")

	treeType := types.NewNamed(types.NewTypeName(0, pkg, "Tree", nil), nil, nil)
	treeStruct := types.NewStruct([]*types.Var{
		types.NewField(0, pkg, "Value", types.NewSlice(treeType), false),
		types.NewField(0, pkg, "Present", types.Typ[types.Bool], false),
	}, nil)
	treeType.SetUnderlying(treeStruct)

	echoFn := types.NewFunc(0, pkg, "Echo", types.NewSignatureType(
		nil, nil, nil,
		types.NewTuple(types.NewParam(0, pkg, "tree", treeType)),
		types.NewTuple(types.NewParam(0, pkg, "", treeType)),
		false,
	))
	pkg.Scope().Insert(treeType.Obj())
	pkg.Scope().Insert(echoFn)
	pkg.MarkComplete()

	lp := &loadedPackage{
		importPath: pkgPath,
		pkg:        pkg,
		factsByPkg: map[string]*packageFacts{
			pkgPath: {
				isLogos: true,
				opts: map[string]map[string]bool{
					"Tree": {"O": true},
				},
				unions:     map[string][]string{},
				bareUnions: map[string]bool{},
			},
		},
	}
	if _, err := buildSchema(lp); err == nil || !strings.Contains(err.Error(), "recursive option type") {
		t.Fatalf("buildSchema(recursive Tree) error = %v, want recursive option diagnostic", err)
	}
}

func TestBuildSchemaDefinedOptionStruct(t *testing.T) {
	pkgPath := "example.com/optopt"
	pkg := types.NewPackage(pkgPath, "optopt")

	seedStruct := types.NewStruct([]*types.Var{
		types.NewField(0, pkg, "Value", types.Typ[types.Int64], false),
		types.NewField(0, pkg, "Present", types.Typ[types.Bool], false),
	}, nil)
	seedType := types.NewNamed(types.NewTypeName(0, pkg, "Seed", nil), seedStruct, nil)

	takeFn := types.NewFunc(0, pkg, "Take", types.NewSignatureType(
		nil, nil, nil,
		types.NewTuple(types.NewParam(0, pkg, "seed", seedType)),
		types.NewTuple(types.NewParam(0, pkg, "", seedType)),
		false,
	))

	pkg.Scope().Insert(seedType.Obj())
	pkg.Scope().Insert(takeFn)
	pkg.MarkComplete()

	lp := &loadedPackage{
		importPath: pkgPath,
		pkg:        pkg,
		factsByPkg: map[string]*packageFacts{
			pkgPath: {
				isLogos: true,
				opts: map[string]map[string]bool{
					"Seed": {"O": true},
				},
				unions:     map[string][]string{},
				bareUnions: map[string]bool{},
			},
		},
	}

	schema, err := buildSchema(lp)
	if err != nil {
		t.Fatalf("buildSchema(Take(Seed) Seed): %v", err)
	}

	var takeOp *Op
	for _, op := range schema.Funcs {
		if op.GoName == "Take" {
			takeOp = op
			break
		}
	}
	if takeOp == nil {
		t.Fatalf("Take op not found in Funcs %+v", schema.Funcs)
	}
	if len(takeOp.Params) != 1 {
		t.Fatalf("Take params = %d, want 1 (%+v)", len(takeOp.Params), takeOp)
	}

	paramType := takeOp.Params[0].Type
	resultType := takeOp.Result

	if paramType.Kind != KindOption || paramType.OptRepr != OptStruct || paramType.Elem == nil || paramType.Elem.Kind != KindInt64 || !types.Identical(paramType.GoType, seedType) {
		t.Fatalf("Take seed param = %+v, want KindOption(OptStruct -> KindInt64) with GoType Seed", paramType)
	}
	if resultType == nil || resultType.Kind != KindOption || resultType.OptRepr != OptStruct || resultType.Elem == nil || resultType.Elem.Kind != KindInt64 || !types.Identical(resultType.GoType, seedType) {
		t.Fatalf("Take result = %+v, want KindOption(OptStruct -> KindInt64) with GoType Seed", resultType)
	}

	if len(schema.Structs) != 0 {
		t.Fatalf("schema registers Seed as a value struct: %+v", schema.Structs)
	}
}

func TestBuildSchemaRejectsRecursiveOption(t *testing.T) {
	pkgPath := "example.com/recopt"
	pkg := types.NewPackage(pkgPath, "recopt")
	treeObj := types.NewTypeName(0, pkg, "Tree", nil)
	treeType := types.NewNamed(treeObj, nil, nil)
	treeType.SetUnderlying(types.NewSlice(treeType))
	echoFn := types.NewFunc(0, pkg, "Echo", types.NewSignatureType(
		nil, nil, nil,
		types.NewTuple(types.NewParam(0, pkg, "tree", treeType)),
		types.NewTuple(types.NewParam(0, pkg, "", treeType)),
		false,
	))
	pkg.Scope().Insert(treeObj)
	pkg.Scope().Insert(echoFn)
	pkg.MarkComplete()

	lp := &loadedPackage{
		importPath: pkgPath,
		pkg:        pkg,
		factsByPkg: map[string]*packageFacts{
			pkgPath: {
				isLogos: true,
				opts: map[string]map[string]bool{
					"Tree": {"O": true},
				},
				unions:     map[string][]string{},
				bareUnions: map[string]bool{},
			},
		},
	}
	if _, err := buildSchema(lp); err == nil || !strings.Contains(err.Error(), "recursive option type") {
		t.Fatalf("buildSchema(recursive option) error = %v, want recursive option diagnostic", err)
	}
}

func TestBuildSchemaAllowsStructBoundedRecursiveOption(t *testing.T) {
	pkgPath := "example.com/recursivebound"
	makePackage := func(paramIsOption bool) *loadedPackage {
		pkg := types.NewPackage(pkgPath, "recursivebound")
		nodeObj := types.NewTypeName(0, pkg, "Node", nil)
		maybeObj := types.NewTypeName(0, pkg, "MaybeNode", nil)
		nodeType := types.NewNamed(nodeObj, nil, nil)
		maybeType := types.NewNamed(maybeObj, nil, nil)
		nodeType.SetUnderlying(types.NewStruct([]*types.Var{
			types.NewField(0, pkg, "Children", types.NewSlice(maybeType), false),
		}, nil))
		maybeType.SetUnderlying(types.NewStruct([]*types.Var{
			types.NewField(0, pkg, "Value", nodeType, false),
			types.NewField(0, pkg, "Present", types.Typ[types.Bool], false),
		}, nil))

		echoType := nodeType
		if paramIsOption {
			echoType = maybeType
		}
		echoFn := types.NewFunc(0, pkg, "Echo", types.NewSignatureType(
			nil, nil, nil,
			types.NewTuple(types.NewParam(0, pkg, "value", echoType)),
			types.NewTuple(types.NewParam(0, pkg, "", echoType)),
			false,
		))
		pkg.Scope().Insert(nodeObj)
		pkg.Scope().Insert(maybeObj)
		pkg.Scope().Insert(echoFn)
		pkg.MarkComplete()
		return &loadedPackage{
			importPath: pkgPath,
			pkg:        pkg,
			factsByPkg: map[string]*packageFacts{
				pkgPath: {
					isLogos: true,
					opts: map[string]map[string]bool{
						"MaybeNode": {"O": true},
					},
					unions:     map[string][]string{},
					bareUnions: map[string]bool{},
				},
			},
		}
	}

	for _, tc := range []struct {
		name          string
		paramIsOption bool
	}{
		{name: "optionFirst", paramIsOption: true},
		{name: "structFirst", paramIsOption: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			schema, err := buildSchema(makePackage(tc.paramIsOption))
			if err != nil {
				t.Fatalf("buildSchema(struct-bounded recursive option): %v", err)
			}
			hasOption := false
			for _, tr := range schema.Types {
				if tr.Kind == KindOption {
					hasOption = true
					break
				}
			}
			if !hasOption {
				t.Fatalf("schema does not contain MaybeNode option: %+v", schema.Types)
			}
		})
	}
}

func TestBuildSchemaRejectsZeroSizedCloseHandle(t *testing.T) {
	dir := t.TempDir()
	writeTestFiles(t, dir, map[string]string{
		"go.mod": "module example.com/zerolease\n\ngo 1.27\n",
		"lease.go": `package zerolease

type Lease struct{}

func Acquire() *Lease { return &Lease{} }

func (l *Lease) Close() {}
`,
	})
	withTestToolchain(t, dir)
	loaded, err := loadSlice(t.Context(), ".", sliceSpec{name: "host", goos: runtime.GOOS, goarch: runtime.GOARCH})
	if err != nil {
		t.Fatalf("loadSlice(zero-sized close handle): %v", err)
	}
	if _, err := buildSchema(loaded); err == nil || !strings.Contains(err.Error(), "zero-sized handle type Lease with Close cannot be bound") {
		t.Fatalf("buildSchema(zero-sized close handle) error = %v, want stable ownership diagnostic", err)
	}
}

func TestBuildSchemaRejections(t *testing.T) {
	pkgPath := "example.com/bad"
	makePkg := func(decls ...types.Object) *loadedPackage {
		pkg := types.NewPackage(pkgPath, "bad")
		for _, obj := range decls {
			pkg.Scope().Insert(obj)
		}
		pkg.MarkComplete()
		return &loadedPackage{
			importPath: pkgPath,
			pkg:        pkg,
			factsByPkg: map[string]*packageFacts{
				pkgPath: {
					isLogos:    true,
					opts:       map[string]map[string]bool{},
					unions:     map[string][]string{},
					bareUnions: map[string]bool{},
				},
			},
		}
	}

	intT := types.Typ[types.Int]
	strT := types.Typ[types.String]
	errT := types.Universe.Lookup("error").Type()

	newFunc := func(pkg *types.Package, name string, params, results []*types.Var, variadic bool, tparams []*types.TypeParam) *types.Func {
		sig := types.NewSignatureType(nil, nil, tparams, types.NewTuple(params...), types.NewTuple(results...), variadic)
		return types.NewFunc(0, pkg, name, sig)
	}

	t.Run("noExportedFuncs", func(t *testing.T) {
		lp := makePkg()
		if _, err := buildSchema(lp); err == nil || !strings.Contains(err.Error(), "exports no bindable functions") {
			t.Fatalf("got %v, want no bindable functions error", err)
		}
	})

	t.Run("variadic", func(t *testing.T) {
		pkg := types.NewPackage(pkgPath, "bad")
		fn := newFunc(pkg, "Join", []*types.Var{types.NewParam(0, pkg, "xs", types.NewSlice(strT))}, nil, true, nil)
		pkg.Scope().Insert(fn)
		pkg.MarkComplete()
		if _, err := buildSchema(&loadedPackage{importPath: pkgPath, pkg: pkg}); err == nil || !strings.Contains(err.Error(), "generic and variadic") {
			t.Fatalf("got %v, want variadic error", err)
		}
	})

	t.Run("generic", func(t *testing.T) {
		pkg := types.NewPackage(pkgPath, "bad")
		tp := types.NewTypeParam(types.NewTypeName(0, pkg, "T", nil), types.NewInterfaceType(nil, nil))
		fn := newFunc(pkg, "Id", []*types.Var{types.NewParam(0, pkg, "x", tp)}, []*types.Var{types.NewParam(0, pkg, "", tp)}, false, []*types.TypeParam{tp})
		pkg.Scope().Insert(fn)
		pkg.MarkComplete()
		if _, err := buildSchema(&loadedPackage{importPath: pkgPath, pkg: pkg}); err == nil || !strings.Contains(err.Error(), "generic and variadic") {
			t.Fatalf("got %v, want generic error", err)
		}
	})

	t.Run("tooManyResults", func(t *testing.T) {
		pkg := types.NewPackage(pkgPath, "bad")
		fn := newFunc(pkg, "Pair", nil, []*types.Var{
			types.NewParam(0, pkg, "", intT),
			types.NewParam(0, pkg, "", strT),
			types.NewParam(0, pkg, "", errT),
		}, false, nil)
		pkg.Scope().Insert(fn)
		pkg.MarkComplete()
		if _, err := buildSchema(&loadedPackage{importPath: pkgPath, pkg: pkg}); err == nil || !strings.Contains(err.Error(), "at most one result") {
			t.Fatalf("got %v, want at most one result error", err)
		}
	})

	t.Run("pointerToPrimitive", func(t *testing.T) {
		pkg := types.NewPackage(pkgPath, "bad")
		fn := newFunc(pkg, "Ptr", []*types.Var{types.NewParam(0, pkg, "p", types.NewPointer(intT))}, nil, false, nil)
		pkg.Scope().Insert(fn)
		pkg.MarkComplete()
		if _, err := buildSchema(&loadedPackage{importPath: pkgPath, pkg: pkg}); err == nil || !strings.Contains(err.Error(), "pointer type *int cannot be bound") {
			t.Fatalf("got %v, want pointer type error", err)
		}
	})

	t.Run("openInterface", func(t *testing.T) {
		pkg := types.NewPackage(pkgPath, "bad")
		anyIface := types.NewInterfaceType(nil, nil)
		anyIface.Complete()
		fn := newFunc(pkg, "Any", []*types.Var{types.NewParam(0, pkg, "x", anyIface)}, nil, false, nil)
		pkg.Scope().Insert(fn)
		pkg.MarkComplete()
		if _, err := buildSchema(&loadedPackage{importPath: pkgPath, pkg: pkg}); err == nil || !strings.Contains(err.Error(), "interface type") {
			t.Fatalf("got %v, want interface type error", err)
		}
	})

	t.Run("barePrimitiveUnion", func(t *testing.T) {
		pkg := types.NewPackage(pkgPath, "bad")
		iface := types.NewInterfaceType(nil, nil)
		iface.Complete()
		uNamed := types.NewNamed(types.NewTypeName(0, pkg, "Scalar", nil), iface, nil)
		fn := newFunc(pkg, "Take", []*types.Var{types.NewParam(0, pkg, "x", uNamed)}, nil, false, nil)
		lp := makePkg(uNamed.Obj(), fn)
		lp.factsByPkg[pkgPath].bareUnions["Scalar"] = true
		if _, err := buildSchema(lp); err == nil || !strings.Contains(err.Error(), "variants must be named types") {
			t.Fatalf("got %v, want closed union bare variant error", err)
		}
	})

	t.Run("nonBasicMapKey", func(t *testing.T) {
		pkg := types.NewPackage(pkgPath, "bad")
		m := types.NewMap(types.NewArray(intT, 2), strT)
		fn := newFunc(pkg, "Lookup", []*types.Var{types.NewParam(0, pkg, "m", m)}, nil, false, nil)
		lp := makePkg(fn)
		if _, err := buildSchema(lp); err == nil || !strings.Contains(err.Error(), "map key") {
			t.Fatalf("got %v, want map key error", err)
		}
	})

	t.Run("unexportedStructField", func(t *testing.T) {
		pkg := types.NewPackage(pkgPath, "bad")
		st := types.NewStruct([]*types.Var{types.NewField(0, pkg, "secret", intT, false)}, nil)
		named := types.NewNamed(types.NewTypeName(0, pkg, "Item", nil), st, nil)
		fn := newFunc(pkg, "Make", nil, []*types.Var{types.NewParam(0, pkg, "", named)}, false, nil)
		lp := makePkg(named.Obj(), fn)
		if _, err := buildSchema(lp); err == nil || !strings.Contains(err.Error(), "must be exported and not embedded") {
			t.Fatalf("got %v, want unexported struct field error", err)
		}
	})

	t.Run("dualValueAndHandleUse", func(t *testing.T) {
		pkg := types.NewPackage(pkgPath, "bad")
		st := types.NewStruct([]*types.Var{types.NewField(0, pkg, "X", intT, false)}, nil)
		named := types.NewNamed(types.NewTypeName(0, pkg, "Node", nil), st, nil)
		f1 := newFunc(pkg, "AsVal", nil, []*types.Var{types.NewParam(0, pkg, "", named)}, false, nil)
		f2 := newFunc(pkg, "AsPtr", nil, []*types.Var{types.NewParam(0, pkg, "", types.NewPointer(named))}, false, nil)
		lp := makePkg(named.Obj(), f1, f2)
		if _, err := buildSchema(lp); err == nil || !strings.Contains(err.Error(), "both a value struct and a pointer handle") {
			t.Fatalf("got %v, want dual value+handle error", err)
		}
	})

	t.Run("invalidCloseSignature", func(t *testing.T) {
		pkg := types.NewPackage(pkgPath, "bad")
		st := types.NewStruct(nil, nil)
		named := types.NewNamed(types.NewTypeName(0, pkg, "Session", nil), st, nil)
		recv := types.NewVar(0, pkg, "s", types.NewPointer(named))
		closeSig := types.NewSignatureType(recv, nil, nil, nil, types.NewTuple(types.NewParam(0, pkg, "", intT)), false)
		named.AddMethod(types.NewFunc(0, pkg, "Close", closeSig))
		openFn := newFunc(pkg, "Open", nil, []*types.Var{types.NewParam(0, pkg, "", types.NewPointer(named))}, false, nil)
		lp := makePkg(named.Obj(), openFn)
		if _, err := buildSchema(lp); err == nil || !strings.Contains(err.Error(), "0-argument Close must return nothing or error") {
			t.Fatalf("got %v, want invalid Close error", err)
		}
	})

	t.Run("reservedTypeName", func(t *testing.T) {
		pkg := types.NewPackage(pkgPath, "bad")
		st := types.NewStruct(nil, nil)
		named := types.NewNamed(types.NewTypeName(0, pkg, "LogosGoError", nil), st, nil)
		fn := newFunc(pkg, "Make", nil, []*types.Var{types.NewParam(0, pkg, "", named)}, false, nil)
		lp := makePkg(named.Obj(), fn)
		if _, err := buildSchema(lp); err == nil || !strings.Contains(err.Error(), "reserved by the generated runtime") {
			t.Fatalf("got %v, want reserved type name error", err)
		}
	})
}
