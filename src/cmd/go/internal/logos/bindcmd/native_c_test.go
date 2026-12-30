// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package bindcmd

import (
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"internal/testenv"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestParseLogosFactsSkipsEmbeddedPayloads(t *testing.T) {
	body := "package p\nopt Fake P0\nunionmember Fake 0000 p.Bad\n"
	raw := "logos-facts 3\n" +
		"fingerprint 0102030405060708\n" +
		"constfn Helper " + itoaTest(len(body)) + "\n" +
		body + "\n" +
		"opt Try P0\n" +
		"unionmember Outcome 0001 example.com/p.Rejected\n" +
		"unionmember Outcome 0000 example.com/p.Approved\n"
	f, err := parseLogosFacts([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if !f.isLogos {
		t.Fatal("expected isLogos = true")
	}
	if f.hasOpt("Fake", "P0") {
		t.Fatal("constfn body leaked into parsed opt facts")
	}
	if !f.hasOpt("Try", "P0") {
		t.Fatal("missing Try P0 opt fact")
	}
	got := f.unions["Outcome"]
	if len(got) != 2 || got[0] != "example.com/p.Approved" || got[1] != "example.com/p.Rejected" {
		t.Fatalf("Outcome union members = %v", got)
	}
}

func itoaTest(n int) string {
	if n == 0 {
		return "0"
	}
	var digits [20]byte
	i := len(digits)
	for n > 0 {
		i--
		digits[i] = byte('0' + n%10)
		n /= 10
	}
	return string(digits[i:])
}

func TestOverlaySelectionFromGOFLAGS(t *testing.T) {
	got := sourceSelectionFromGOFLAGS([]string{"-mod=readonly", "-tags=alpha", "-overlay=ov.json"})
	if !strings.Contains(got, "-tags=alpha") || !strings.Contains(got, "-overlay=") || !strings.Contains(got, "ov.json") {
		t.Fatalf("sourceSelectionFromGOFLAGS = %q", got)
	}
}

func TestNativeBridgeAndCCodegenCollisionAndRecursion(t *testing.T) {
	const src = `package p

import "context"

type Node struct {
	Value int64
	Next  *Node
}

type Error struct {
	Code int32
}

type Engine struct {
	count int64
}

func NewEngine(seed int64) *Engine       { return &Engine{count: seed} }
func NewEngineChecked(seed int64) (*Engine, error) { return &Engine{count: seed}, nil }
func NewEngineContext(ctx context.Context, seed int64) *Engine { return &Engine{count: seed} }
func NewEnginePair(seed int64) (*Engine, string) { return &Engine{count: seed}, "ok" }
func (e *Engine) Add(delta int64) int64  { e.count += delta; return e.count }
func ErrorClear(x int32) int32           { return x + 1 }
func FlipTree(n *Node) *Node             { return n }
func Split(s string) (string, int32)     { return s, int32(len(s)) }
`
	imports := importer.Default()
	bound := checkSource(t, imports, src)
	s, err := extractNativeSchema(bound, imports, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	var nodeDef *structDef
	for _, sd := range s.Structs {
		if sd.Name == "Node" {
			nodeDef = sd
		}
	}
	if nodeDef == nil || len(nodeDef.Fields) != 2 || !nodeDef.Fields[1].Boxed {
		t.Fatalf("expected Node.Next to be marked Boxed: %+v", nodeDef)
	}
	bridgeBytes, err := generateNativeBridge(s)
	if err != nil {
		t.Fatal(err)
	}
	typecheckStrippedNativeBridge(t, imports, bound, bridgeBytes)

	art := generateCBindings(s)
	hdr := string(art.Header)
	for _, want := range []string{
		"logos_p_Node_t *next;",
		"int32_t logos_p_error_clear_fn(int32_t x, int32_t *out, logos_p_error_t *err);",
		"int32_t logos_p_Engine_add(logos_p_Engine_t self, int64_t delta, int64_t *out, logos_p_error_t *err);",
		"logos_p_split_result_t",
	} {
		if !strings.Contains(hdr, want) {
			t.Errorf("C header missing %q:\n%s", want, hdr)
		}
	}

	srcText := string(art.Source)
	for _, want := range []string{
		"(out == NULL ? NULL : &fast_out)",
		"c_release_discarded_logos_p_handle(tmp.id,",
		"c_release_discarded_logos_p_handle(tmp.r0.id,",
		"depth+2u",
	} {
		if !strings.Contains(srcText, want) {
			t.Errorf("C source missing discarded-handle cleanup %q:\n%s", want, srcText)
		}
	}
}

func TestNormalizeBindOverlayMakesMappingsAbsolute(t *testing.T) {
	dir := t.TempDir()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := os.Chdir(old); err != nil {
			t.Errorf("restore cwd: %v", err)
		}
	}()
	defer cleanupNormalizedOverlays()
	if err := os.Mkdir("replace", 0o777); err != nil {
		t.Fatal(err)
	}
	overlay := `{"Replace":{"api.go":"replace/api.go","deleted.go":""}}`
	if err := os.WriteFile("ov.json", []byte(overlay), 0o666); err != nil {
		t.Fatal(err)
	}
	normalizedPath, err := normalizeBindOverlay("ov.json")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(normalizedPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		filepath.Join(dir, "api.go"),
		filepath.Join(dir, "replace", "api.go"),
		filepath.Join(dir, "deleted.go"),
	} {
		if !strings.Contains(string(data), want) {
			t.Errorf("normalized overlay missing %q: %s", want, data)
		}
	}
}

func TestNormalizeOverlayFlagsUsesOnlyEffectiveOverlay(t *testing.T) {
	defer cleanupNormalizedOverlays()
	dir := t.TempDir()
	valid := filepath.Join(dir, "project.json")
	if err := os.WriteFile(valid, []byte(`{"Replace":{"api.go":"replacement.go"}}`), 0o666); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(dir, "missing.json")
	flags, err := normalizeOverlayFlags([]string{"-overlay", missing, "-tags=alpha", "-overlay=" + valid})
	if err != nil {
		t.Fatalf("effective overlay normalization failed: %v", err)
	}
	joined := strings.Join(flags, " ")
	if strings.Contains(joined, missing) {
		t.Fatalf("superseded missing overlay retained in %q", joined)
	}
	if !strings.Contains(joined, "-tags=alpha") {
		t.Fatalf("non-overlay flag dropped from %q", joined)
	}
	count := 0
	for _, flag := range flags {
		if strings.HasPrefix(flag, "-overlay=") {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("normalized flags contain %d overlay entries: %q", count, joined)
	}
}

func TestNormalizeBindOverlayRejectsInvalidDuplicateKeys(t *testing.T) {
	defer cleanupNormalizedOverlays()
	dir := t.TempDir()
	for name, overlay := range map[string]string{
		"dup.json":   `{"Replace":{"api.go":"variantA.go","./api.go":"variantB.go"}}`,
		"empty.json": `{"Replace":{"":"variant.go"}}`,
	} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(overlay), 0o666); err != nil {
			t.Fatal(err)
		}
		if normalized, err := normalizeBindOverlay(path); err == nil {
			t.Fatalf("normalizeBindOverlay(%s) = %q, want validation error", name, normalized)
		}
	}
}

func TestNativeSchemaRejectsRecursiveCollection(t *testing.T) {
	const src = `package p

type Tree []Tree
func Echo(t Tree) Tree { return t }
`
	imports := importer.Default()
	bound := checkSource(t, imports, src)
	_, err := extractNativeSchema(bound, imports, nil, "")
	if err == nil || !strings.Contains(err.Error(), "recursive collection type") {
		t.Fatalf("recursive collection error = %v", err)
	}
}

func TestNativeSchemaAllowsNamedSliceRecursiveThroughStruct(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  string
	}{
		{"slice first", `package p

type Nodes []Node
type Node struct { Children Nodes }
func Echo(n Nodes) Nodes { return n }
`},
		{"struct first", `package p

type Nodes []Node
type Node struct { Children Nodes }
func A() Node { return Node{} }
func Echo(n Nodes) Nodes { return n }
`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			imports := importer.Default()
			bound := checkSource(t, imports, tc.src)
			s, err := extractNativeSchema(bound, imports, nil, "")
			if err != nil {
				t.Fatalf("named slice recursive through struct rejected: %v", err)
			}
			if len(s.Structs) != 1 {
				t.Fatalf("schema structs=%d, want 1", len(s.Structs))
			}
			bridge, err := generateNativeBridge(s)
			if err != nil {
				t.Fatalf("generate native bridge: %v", err)
			}
			typecheckStrippedNativeBridge(t, imports, bound, bridge)
			art := generateCBindings(s)
			if !strings.Contains(string(art.Header), "children") {
				t.Fatalf("generated C header lacks recursive children field:\n%s", art.Header)
			}
		})
	}
}

func TestNativeSchemaRecursiveCollectionsUseCompatibleCTypes(t *testing.T) {
	const src = `package p

type Nodes []Node
type Groups []Nodes
type Node struct { Children Groups }

func ARead() Nodes { return nil }
func GetChildren(n Node) Groups { return n.Children }
`
	imports := importer.Default()
	bound := checkSource(t, imports, src)
	s, err := extractNativeSchema(bound, imports, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	var node *structDef
	for _, sd := range s.Structs {
		if sd.Name == "Node" {
			node = sd
		}
	}
	if node == nil || len(node.Fields) != 1 {
		t.Fatalf("Node fields = %+v", node)
	}
	var getChildren *bindFunc
	for _, fn := range s.Funcs {
		if fn.Name == "GetChildren" {
			getChildren = fn
		}
	}
	if getChildren == nil || len(getChildren.Results) != 1 {
		t.Fatalf("GetChildren = %+v", getChildren)
	}
	fieldType := node.Fields[0].Type
	resultType := getChildren.Results[0]
	if fieldType != resultType || fieldType.Key != resultType.Key {
		t.Fatalf("recursive collection identities differ: field=%p %q result=%p %q", fieldType, fieldType.Key, resultType, resultType.Key)
	}

	cc, err := exec.LookPath("gcc")
	if err != nil {
		cc, err = exec.LookPath("clang")
		if err != nil {
			t.Skip("neither gcc nor clang on PATH")
		}
	}
	art := generateCBindings(s)
	if !strings.Contains(string(art.Header), "logos_p_get_children") {
		t.Fatalf("generated header lacks GetChildren wrapper:\n%s", art.Header)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, art.HeaderName), art.Header, 0o666); err != nil {
		t.Fatal(err)
	}
	harness := `#include "logos_p.h"
void check_recursive_collection_types(void) {
	logos_p_Node_t node = {0};
	logos_p_error_t err = {0};
	(void)logos_p_get_children(&node, &node.children, &err);
}
`
	compile := exec.CommandContext(t.Context(), cc, "-std=c11", "-Wall", "-Wextra", "-Werror", "-Wpedantic", "-fsyntax-only", "-I", dir, "-x", "c", "-")
	compile.Stdin = strings.NewReader(harness)
	if out, err := compile.CombinedOutput(); err != nil {
		t.Fatalf("recursive collection C compatibility check failed: %v\n%s\nheader:\n%s", err, out, art.Header)
	}
}

func TestNativeSchemaRejectsCollectionOnlyCycleInsideStruct(t *testing.T) {
	const src = `package p

type Tree []Tree
type Node struct { Children Tree }
func Echo(n Node) Node { return n }
`
	imports := importer.Default()
	bound := checkSource(t, imports, src)
	_, err := extractNativeSchema(bound, imports, nil, "")
	if err == nil || !strings.Contains(err.Error(), "recursive collection type") {
		t.Fatalf("collection-only recursive error = %v", err)
	}
}

func TestNativeSchemaNamedCollectionsKeepPointerProjection(t *testing.T) {
	const srcTmpl = `package p

type IntList []*int32
type IntPair [2]*int32
type IntMap map[string]*int32

func %sList(v IntList) {}
func %sPair(v IntPair) {}
func %sMap(v IntMap) {}
func %sList(v IntList) {}
func %sPair(v IntPair) {}
func %sMap(v IntMap) {}
`
	for _, tc := range []struct {
		name     string
		first    string
		second   string
		nullable string
	}{
		{name: "nullable first", first: "ANullable", second: "ZNonNil", nullable: "ANullable"},
		{name: "non-nil first", first: "ANonNil", second: "ZNullable", nullable: "ZNullable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// A LoGOs *int32 element is a non-nil pointer unless an opt
			// fact marks it *int32? (nullable, nil element allowed).
			factsText := "logos-facts 3\n"
			for _, suffix := range []string{"List", "Pair", "Map"} {
				factsText += fmt.Sprintf("opt %s%s P0.E\n", tc.nullable, suffix)
			}
			facts, err := parseLogosFacts([]byte(factsText))
			if err != nil {
				t.Fatal(err)
			}
			imports := importer.Default()
			src := fmt.Sprintf(srcTmpl, tc.first, tc.first, tc.first, tc.second, tc.second, tc.second)
			bound := checkSource(t, imports, src)
			s, err := extractNativeSchema(bound, imports, map[string]*logosPkgFacts{bound.Path(): facts}, "")
			if err != nil {
				t.Fatal(err)
			}
			nonNilPrefix := tc.first
			if tc.nullable == tc.first {
				nonNilPrefix = tc.second
			}
			byName := map[string]*bindFunc{}
			for _, fn := range s.Funcs {
				byName[fn.Name] = fn
			}
			for _, suffix := range []string{"List", "Pair", "Map"} {
				nullableFn := byName[tc.nullable+suffix]
				nonNilFn := byName[nonNilPrefix+suffix]
				if nullableFn == nil || nonNilFn == nil || len(nullableFn.Params) != 1 || len(nonNilFn.Params) != 1 {
					t.Fatalf("%s funcs = %v, %v", suffix, nullableFn, nonNilFn)
				}
				nullable := nullableFn.Params[0].Type
				nonNil := nonNilFn.Params[0].Type
				if nullable.Elem == nil || nullable.Elem.Kind != kindOption {
					t.Fatalf("%s nullable element = %+v, want kindOption", suffix, nullable.Elem)
				}
				if nonNil.Elem == nil || nonNil.Elem.Kind != kindNonNilPtr {
					t.Fatalf("%s non-nil element = %+v, want kindNonNilPtr", suffix, nonNil.Elem)
				}
				if nullable == nonNil || nullable.Key == nonNil.Key {
					t.Fatalf("%s projections interned together: nullable=%p %q nonNil=%p %q", suffix, nullable, nullable.Key, nonNil, nonNil.Key)
				}
			}
		})
	}
}

func TestNativeBridgeReleasesStreamWriterBeforeDemandWait(t *testing.T) {
	const src = `package p

import "iter"

func Items() iter.Seq[int32] { return nil }
`
	imports := importer.Default()
	bound := checkSource(t, imports, src)
	s, err := extractNativeSchema(bound, imports, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	bridge, err := generateNativeBridge(s)
	if err != nil {
		t.Fatal(err)
	}
	typecheckStrippedNativeBridge(t, imports, bound, bridge)
	text := string(bridge)
	put := strings.Index(text, "logosPutWriter(sw)\n\t\t\t\tif !awaitDemand()")
	if put < 0 {
		t.Fatalf("stream writer is not returned before waiting for demand:\n%s", text)
	}
}

func TestNativeSchemaStreamOptionalPointerFactPath(t *testing.T) {
	const src = `package p

import "iter"

type Item struct { Value int32 }
func Items() iter.Seq[*Item] { return nil }
`
	imports := importer.Default()
	bound := checkSource(t, imports, src)
	facts, err := parseLogosFacts([]byte("logos-facts 3\nopt Items R0.P0.P0\n"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := extractNativeSchema(bound, imports, map[string]*logosPkgFacts{bound.Path(): facts}, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Funcs) != 1 || s.Funcs[0].Stream == nil || s.Funcs[0].Stream.Elem.Kind != kindOption {
		t.Fatalf("stream element = %+v, want pointer option", s.Funcs)
	}
}

func TestCCodegenRecursiveSliceStructDefinesOnce(t *testing.T) {
	for _, tc := range []struct {
		name  string
		field string
		want  string
	}{
		{name: "slice", field: "Children []Node", want: "logos_p_Node_t *data;"},
		{name: "map", field: "Children map[string]Node", want: "logos_p_Node_t value;"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "package p\n\ntype Node struct { " + tc.field + " }\nfunc Echo(n Node) Node { return n }\n"
			imports := importer.Default()
			bound := checkSource(t, imports, src)
			s, err := extractNativeSchema(bound, imports, nil, "")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := generateNativeBridge(s); err != nil {
				t.Fatal(err)
			}
			hdr := string(generateCBindings(s).Header)
			if got := strings.Count(hdr, "struct logos_p_Node {"); got != 1 {
				t.Fatalf("recursive Node struct definitions = %d:\n%s", got, hdr)
			}
			if !strings.Contains(hdr, tc.want) {
				t.Fatalf("recursive %s does not use indirect/complete node storage %q:\n%s", tc.name, tc.want, hdr)
			}
		})
	}
}

func typecheckStrippedNativeBridge(t *testing.T, imports types.Importer, bound *types.Package, rawBridge []byte) {
	t.Helper()
	text := string(rawBridge)
	head, tail, ok := strings.Cut(text, "import \"C\"\n")
	if !ok {
		t.Fatal("bridge missing cgo import")
	}
	// Strip cgo-dependent runtime/export tail and check all pure-Go generated codecs & dispatch.
	dispatchIdx := strings.Index(tail, "func logosNativeDispatch(")
	codecsIdx := strings.Index(tail, "\nfunc logosEnc") + 1
	if dispatchIdx < 0 || codecsIdx < 0 {
		t.Fatalf("bridge missing codecs or dispatch:\n%s", text)
	}
	fastIdx := strings.Index(tail[codecsIdx:], "\n//export ")
	codecsPart := tail[codecsIdx:dispatchIdx]
	if fastIdx >= 0 && codecsIdx+fastIdx < dispatchIdx {
		codecsPart = tail[codecsIdx : codecsIdx+fastIdx]
	}
	impEnd := strings.Index(tail, "\n)\n")
	importsBlock := tail[:impEnd+3]

	stubRuntime := `
var (
	_ = bytes.Clone
	_ = context.Background
	_ = binary.LittleEndian
	_ = errors.New
	_ = fmt.Sprint
	_ = math.Float64bits
	_ = sync.Mutex{}
	_ = atomic.Uint64{}
	_ = unsafe.Pointer(nil)
)
const (
	logosStatusOK int32 = 0
	logosStatusError int32 = 1
	logosStatusPanic int32 = 2
	logosStatusHandle int32 = 3
	logosStatusWire int32 = 4
	logosMaxWireLen = 1<<31 - 1
	logosMaxWireDepth = 512
)
func logosIsLittleEndian() bool { return true }
type logosWireWriter struct{ b []byte; depth int }
func (*logosWireWriter) enter() bool { return true }
func (*logosWireWriter) leave() {}
func (*logosWireWriter) trackHandle(uint64, int) {}
func (*logosWireWriter) rollbackHandles() {}
func logosGetWriter() *logosWireWriter { return nil }
func logosPutWriter(*logosWireWriter) {}
func (*logosWireWriter) u8(uint8) {}
func (*logosWireWriter) u16(uint16) {}
func (*logosWireWriter) u32(uint32) {}
func (*logosWireWriter) u64(uint64) {}
func (*logosWireWriter) count(int) bool { return true }
type logosWireReader struct{ b []byte; depth int }
func (*logosWireReader) enter() bool { return true }
func (*logosWireReader) leave() {}
func (*logosWireReader) take(int) ([]byte, bool) { return nil, true }
func (*logosWireReader) u8() (uint8, bool) { return 0, true }
func (*logosWireReader) u16() (uint16, bool) { return 0, true }
func (*logosWireReader) u32() (uint32, bool) { return 0, true }
func (*logosWireReader) u64() (uint64, bool) { return 0, true }
func (*logosWireReader) count() (int, bool) { return 0, true }
func (*logosWireReader) end() bool { return true }
func logosRegisterHandle(int, any) uint64 { return 1 }
func logosLookupHandle(uint64, int) (any, bool) { return nil, false }
func logosStartTokenContext(uint64) (context.Context, func()) { return context.Background(), func() {} }
func logosStartStream(uint64, func(context.Context, func(int32, []byte) bool, func() bool)) uint64 { return 1 }
`
	pureSrc := head + importsBlock + stubRuntime + codecsPart + tail[dispatchIdx:]
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "bridge.go", pureSrc, 0)
	if err != nil {
		t.Fatalf("parse stripped bridge: %v\n%s", err, pureSrc)
	}
	conf := types.Config{Importer: sourceImporter{imports, bound}}
	if _, err := conf.Check("main", fset, []*ast.File{f}, nil); err != nil {
		t.Fatalf("typecheck stripped bridge: %v\n%s", err, pureSrc)
	}
}

func writeSampleLogosModule(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	mustWrite := func(rel, content string) {
		t.Helper()
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite("go.mod", "module example.com/vault\n\ngo 1.27\n")
	mustWrite("logos.toml", "[build]\ncgo = \"forbid\"\n")
	mustWrite("vault.lgo", `package vault

import (
	"context"
	"errors"
	"iter"
	"sync"
)

type Approved struct {
	Token string
	Digest [4]uint8
}

type Rejected struct {
	Code   int32
	Reason string
}

type Decision interface {
	Approved | Rejected
}

type ScalarChoice interface {
	int | string | Rejected
}

type Node struct {
	Label string
	Score float64
	Tags  map[string]int32
	Items []string
	Note  string?
	Next  *Node?
}

type Vault struct {
	mu    sync.Mutex
	total int64
}

func NewVault(initial int64) *Vault {
	return &Vault{total: initial}
}

func (v *Vault) Add(delta int64) int64 {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.total += delta
	return v.total
}

func (v *Vault) Total() int64 {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.total
}

func FastMul(a int64, b int64) int64 {
	return a * b
}

func SafeDiv(a float64, b float64) (float64, error) {
	if b == 0 {
		return 0, errors.New("divide by zero")
	}
	return a / b, nil
}

func TriggerPanic(tag string) (int32, error) {
	panic("boom:" + tag)
}

func SplitPair(input string) (string, int32, error) {
	left, right, ok := cutColon(input)
	if !ok {
		return "", 0, errors.New("missing colon")
	}
	return left, int32(len(right)), nil
}

func cutColon(s string) (string, string, bool) {
	for i := 0; i < len(s); i++ {
		if s[i] == ':' {
			return s[:i], s[i+1:], true
		}
	}
	return "", "", false
}

func Evaluate(approve bool, token string) Decision {
	if approve {
		return Approved{Token: token, Digest: [4]uint8{10, 20, 30, 40}}
	}
	return Rejected{Code: 403, Reason: "denied:" + token}
}

func ChooseScalar(number bool) ScalarChoice {
	if number {
		return int(77)
	}
	return "text"
}

func ChooseRejected() ScalarChoice {
	return Rejected{Code: 404, Reason: "named"}
}

func CyclicNode() Node {
	n := Node{Label: "cycle"}
	n.Next = &n
	return n
}

func TouchNode(root Node) int32 {
	return 1
}

func SummarizeTree(root Node) (int32, string) {
	count := int32(1)
	joined := root.Label
	note := root.Note
	if note != nil {
		joined += "(" + note + ")"
	}
	cur := root.Next
	for {
		next := cur
		if next == nil {
			break
		}
		count++
		joined += "->" + next.Label
		cur = next.Next
	}
	return count, joined
}

func EchoBytes(raw []byte) []byte {
	out := make([]byte, len(raw))
	for i, b := range raw {
		out[i] = b ^ 0xff
	}
	return out
}

func WaitForCancel(ctx context.Context) (string, error) {
	<-ctx.Done()
	return "", ctx.Err()
}

func RangeSquares(limit int32) iter.Seq[int64] {
	for i := int32(1); i <= limit; i++ {
		yield int64(i) * int64(i)
	}
}

func BlockingCount(ctx context.Context) iter.Seq[int64] {
	yield 1
	<-ctx.Done()
}

func MaybeNodes() iter.Seq[*Node?] {
	var missing *Node?
	yield missing
	present := &Node{Label: "present"}
	yield present
}

func CheckedCount(ctx context.Context, limit int32, failAt int32) iter.Seq2[int32, error] {
	for i := int32(1); i <= limit; i++ {
		if err := ctx.Err(); err != nil {
			yield 0, err
			return
		}
		if i == failAt {
			yield 0, errors.New("stopped at target")
			return
		}
		yield i * 10, nil
	}
}
`)
	return dir
}

func logosBinary(t *testing.T) string {
	t.Helper()
	goTool := testenv.GoToolPath(t)
	logos := filepath.Join(filepath.Dir(goTool), "logos")
	if runtime.GOOS == "windows" {
		logos += ".exe"
	}
	if _, err := os.Stat(logos); err != nil {
		t.Skipf("installed logos binary not found at %s", logos)
	}
	return logos
}

func TestEndToEndCBindingsGoOverlay(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping end-to-end overlay binding build in -short mode")
	}
	testenv.MustHaveGoBuild(t)
	testenv.MustHaveCGO(t)
	logos := logosBinary(t)
	modDir := t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		full := filepath.Join(modDir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.com/overlay\n\ngo 1.27\n")
	write("api.go", "package overlay\n\nfunc Original() int32 { return 1 }\n")
	write("replacement/api.go", "package overlay\n\nfunc Original() int32 { return 2 }\n\nfunc AddedByOverlay() int32 { return 3 }\n")
	write("ov.json", `{"Replace":{"api.go":"replacement/api.go"}}`)

	outDir := filepath.Join(t.TempDir(), "cbind")
	cmd := exec.CommandContext(t.Context(), logos, "bind", "-target", "c", "-format", "shared", "-o", outDir, ".")
	cmd.Dir = modDir
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GOFLAGS=") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, "GOFLAGS=-overlay=ov.json")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("logos bind with relative overlay failed: %v\n%s", err, out)
	}
	header, err := os.ReadFile(filepath.Join(outDir, "include", "logos_overlay.h"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(header), "logos_overlay_added_by_overlay") {
		t.Fatalf("generated header omits overlaid export:\n%s", header)
	}
}

func TestEndToEndCBindingsSharedAndStatic(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping end-to-end native C binding build in -short mode")
	}
	testenv.MustHaveGoBuild(t)
	testenv.MustHaveCGO(t)
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skipf("POSIX pthread C harness requires linux or darwin, got %s", runtime.GOOS)
	}
	cc, err := exec.LookPath("gcc")
	if err != nil {
		cc, err = exec.LookPath("clang")
		if err != nil {
			t.Skip("neither gcc nor clang on PATH")
		}
	}
	logos := logosBinary(t)
	modDir := writeSampleLogosModule(t)

	const cHarness = `
#define _POSIX_C_SOURCE 200809L
#include "logos_vault.h"
#include <time.h>
#include <assert.h>
#include <math.h>
#include <pthread.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

static void *cancel_worker(void *arg) {
	logos_vault_token_t tok = *(logos_vault_token_t *)arg;
	struct timespec ts = {0, 40000000L};
	nanosleep(&ts, NULL);
	logos_vault_cancel_trigger(tok);
	return NULL;
}

typedef struct {
	logos_vault_range_squares_stream_t *stream;
	int64_t value;
	bool has;
	int32_t code;
} pull_job_t;

static void *pull_worker(void *arg) {
	pull_job_t *job = (pull_job_t *)arg;
	logos_vault_error_t err = {0};
	job->code = logos_vault_range_squares_next(job->stream, &job->value, &job->has, &err);
	logos_vault_error_clear(&err);
	return NULL;
}

typedef struct {
	logos_vault_blocking_count_stream_t stream;
	int64_t value;
	bool has;
	int32_t code;
} blocking_pull_job_t;

static void *blocking_pull_worker(void *arg) {
	blocking_pull_job_t *job = (blocking_pull_job_t *)arg;
	logos_vault_error_t err = {0};
	job->code = logos_vault_blocking_count_next(&job->stream, &job->value, &job->has, &err);
	logos_vault_error_clear(&err);
	return NULL;
}

int main(void) {
	logos_vault_error_t err = {0};

	/* 1. Register-direct scalar fast-path */
	int64_t prod = 0;
	assert(logos_vault_fast_mul(6, 7, &prod, &err) == LOGOS_VAULT_OK);
	assert(prod == 42);

	double quot = 0.0;
	assert(logos_vault_safe_div(9.0, 2.0, &quot, &err) == LOGOS_VAULT_OK);
	assert(fabs(quot - 4.5) < 1e-9);
	assert(logos_vault_safe_div(1.0, 0.0, &quot, &err) == LOGOS_VAULT_ERR_GO);
	assert(err.message != NULL && strstr(err.message, "divide by zero") != NULL);
	logos_vault_error_clear(&err);

	/* 2. Boundary panic containment */
	int32_t pval = 0;
	assert(logos_vault_trigger_panic(logos_vault_str("c11"), &pval, &err) == LOGOS_VAULT_ERR_PANIC);
	assert(err.message != NULL && strstr(err.message, "panic: boom:c11") != NULL);
	logos_vault_error_clear(&err);

	/* 3. Stateful handle + ABA generation check */
	logos_vault_Vault_t vault = {0};
	assert(logos_vault_new_vault(100, &vault, &err) == LOGOS_VAULT_OK);
	assert(vault.id != 0);
	uint64_t stale_id = vault.id;

	int64_t sum = 0;
	assert(logos_vault_Vault_add(vault, 25, &sum, &err) == LOGOS_VAULT_OK);
	assert(sum == 125);
	assert(logos_vault_Vault_total(vault, &sum, &err) == LOGOS_VAULT_OK);
	assert(sum == 125);

	assert(logos_vault_Vault_release(&vault, &err) == LOGOS_VAULT_OK);
	assert(vault.id == 0);
	assert(logos_vault_new_vault(100, NULL, &err) == LOGOS_VAULT_OK);

	logos_vault_Vault_t stale = { stale_id };
	assert(logos_vault_Vault_total(stale, &sum, &err) == LOGOS_VAULT_ERR_HANDLE);
	logos_vault_error_clear(&err);

	/* 4. Multi-value result tuple & byte slices */
	logos_vault_split_pair_result_t pair = {0};
	assert(logos_vault_split_pair(logos_vault_str("host:8080"), &pair, &err) == LOGOS_VAULT_OK);
	assert(strcmp(pair.r0.data, "host") == 0);
	assert(pair.r1 == 4);
	logos_vault_split_pair_result_free(&pair);

	uint8_t raw_in[3] = { 0x00, 0x0f, 0xff };
	logos_vault_bytes_t raw_out = {0};
	assert(logos_vault_echo_bytes(logos_vault_bytes_view(raw_in, 3), &raw_out, &err) == LOGOS_VAULT_OK);
	assert(raw_out.len == 3 && raw_out.data[0] == 0xff && raw_out.data[1] == 0xf0 && raw_out.data[2] == 0x00);
	logos_vault_bytes_free(&raw_out);

	/* 5. LoGOs closed union projection */
	logos_vault_Decision_t dec = {0};
	assert(logos_vault_evaluate(true, logos_vault_str("jwt"), &dec, &err) == LOGOS_VAULT_OK);
	assert(dec.tag == LOGOS_VAULT_DECISION_APPROVED);
	assert(strcmp(dec.as.approved.token.data, "jwt") == 0);
	assert(dec.as.approved.digest.items[0] == 10 && dec.as.approved.digest.items[3] == 40);
	logos_vault_Decision_free(&dec);

	assert(logos_vault_evaluate(false, logos_vault_str("bad"), &dec, &err) == LOGOS_VAULT_OK);
	assert(dec.tag == LOGOS_VAULT_DECISION_REJECTED);
	assert(dec.as.rejected.code == 403 && strcmp(dec.as.rejected.reason.data, "denied:bad") == 0);
	logos_vault_Decision_free(&dec);

	logos_vault_ScalarChoice_t scalar = {0};
	assert(logos_vault_choose_scalar(true, &scalar, &err) == LOGOS_VAULT_OK);
	assert(scalar.tag == LOGOS_VAULT_SCALARCHOICE_INT && scalar.as.int_ == 77);
	logos_vault_ScalarChoice_free(&scalar);
	assert(logos_vault_choose_scalar(false, &scalar, &err) == LOGOS_VAULT_OK);
	assert(scalar.tag == LOGOS_VAULT_SCALARCHOICE_STRING && strcmp(scalar.as.string.data, "text") == 0);
	logos_vault_ScalarChoice_free(&scalar);
	assert(logos_vault_choose_rejected(&scalar, &err) == LOGOS_VAULT_OK);
	assert(scalar.tag == LOGOS_VAULT_SCALARCHOICE_REJECTED && scalar.as.rejected.code == 404 && strcmp(scalar.as.rejected.reason.data, "named") == 0);
	logos_vault_ScalarChoice_free(&scalar);

	logos_vault_Node_t cyclic = {0};
	assert(logos_vault_cyclic_node(&cyclic, &err) == LOGOS_VAULT_ERR_WIRE);
	assert(err.message != NULL && strstr(err.message, "wire nesting exceeds limit") != NULL);
	logos_vault_error_clear(&err);

	logos_vault_Node_t input_cycle = {0};
	input_cycle.next = &input_cycle;
	int32_t touched = 0;
	assert(logos_vault_touch_node(&input_cycle, &touched, &err) == LOGOS_VAULT_ERR_WIRE);
	assert(err.message != NULL && strstr(err.message, "failed to encode argument 0") != NULL);
	logos_vault_error_clear(&err);

	enum { chain_ok_nodes = 256, chain_over_nodes = 257 };
	logos_vault_Node_t *chain = (logos_vault_Node_t *)calloc(chain_over_nodes, sizeof(*chain));
	assert(chain != NULL);
	for (size_t i = 0; i + 1 < chain_ok_nodes; i++) {
		chain[i].next = &chain[i + 1];
	}
	assert(logos_vault_touch_node(&chain[0], &touched, &err) == LOGOS_VAULT_OK);
	assert(touched == 1);
	chain[chain_ok_nodes - 1].next = &chain[chain_ok_nodes];
	assert(logos_vault_touch_node(&chain[0], &touched, &err) == LOGOS_VAULT_ERR_WIRE);
	assert(err.message != NULL && strstr(err.message, "failed to encode argument 0") != NULL);
	logos_vault_error_clear(&err);
	free(chain);

	/* 6. Recursive struct, option T?, *Node?, map, and slice */
	logos_vault_Node_t child = {0};
	child.label = logos_vault_str("leaf");
	child.score = 1.5;

	logos_vault_map_str_i32_entry_t tag_entry;
	tag_entry.key = logos_vault_str("env");
	tag_entry.value = 7;
	logos_vault_string_t item_str = logos_vault_str("a");

	logos_vault_Node_t root = {0};
	root.label = logos_vault_str("root");
	root.score = 9.5;
	root.tags.entries = &tag_entry;
	root.tags.len = 1;
	root.items.data = &item_str;
	root.items.len = 1;
	root.note.present = true;
	root.note.value = logos_vault_str("top");
	root.next = &child;

	logos_vault_summarize_tree_result_t tree_res = {0};
	assert(logos_vault_summarize_tree(&root, &tree_res, &err) == LOGOS_VAULT_OK);
	assert(tree_res.r0 == 2);
	assert(strcmp(tree_res.r1.data, "root(top)->leaf") == 0);
	logos_vault_summarize_tree_result_free(&tree_res);

	/* 7. Async context cancellation from pthread */
	logos_vault_token_t tok = logos_vault_cancel_new();
	pthread_t tid;
	assert(pthread_create(&tid, NULL, cancel_worker, &tok) == 0);
	logos_vault_string_t wait_out = {0};
	assert(logos_vault_wait_for_cancel(tok, &wait_out, &err) == LOGOS_VAULT_ERR_GO);
	pthread_join(tid, NULL);
	assert(err.message != NULL && strstr(err.message, "canceled") != NULL);
	logos_vault_error_clear(&err);
	logos_vault_cancel_close(&tok);

	/* 8. Pull streams: iter.Seq and iter.Seq2 + early close */
	logos_vault_range_squares_stream_t sq = {0};
	assert(logos_vault_range_squares(4, &sq, &err) == LOGOS_VAULT_OK);
	int64_t item = 0;
	bool has = false;
	int64_t total_sq = 0;
	while (1) {
		assert(logos_vault_range_squares_next(&sq, &item, &has, &err) == LOGOS_VAULT_OK);
		if (!has) break;
		total_sq += item;
	}
	assert(total_sq == 30); /* 1 + 4 + 9 + 16 */
	logos_vault_range_squares_close(&sq);

	logos_vault_range_squares_stream_t concurrent_sq = {0};
	assert(logos_vault_range_squares(2, &concurrent_sq, &err) == LOGOS_VAULT_OK);
	pull_job_t jobs[2] = {{&concurrent_sq, 0, false, 0}, {&concurrent_sq, 0, false, 0}};
	pthread_t pull_threads[2];
	assert(pthread_create(&pull_threads[0], NULL, pull_worker, &jobs[0]) == 0);
	assert(pthread_create(&pull_threads[1], NULL, pull_worker, &jobs[1]) == 0);
	assert(pthread_join(pull_threads[0], NULL) == 0);
	assert(pthread_join(pull_threads[1], NULL) == 0);
	assert(jobs[0].code == LOGOS_VAULT_OK && jobs[1].code == LOGOS_VAULT_OK);
	assert(jobs[0].has && jobs[1].has);
	assert((jobs[0].value == 1 && jobs[1].value == 4) || (jobs[0].value == 4 && jobs[1].value == 1));
	logos_vault_range_squares_close(&concurrent_sq);

	logos_vault_token_t blocking_tok = logos_vault_cancel_new();
	logos_vault_blocking_count_stream_t blocking_stream = {0};
	assert(logos_vault_blocking_count(blocking_tok, &blocking_stream, &err) == LOGOS_VAULT_OK);
	assert(logos_vault_blocking_count_next(&blocking_stream, &item, &has, &err) == LOGOS_VAULT_OK);
	assert(has && item == 1);
	blocking_pull_job_t blocking_job = {blocking_stream, 0, false, 0};
	pthread_t blocking_tid;
	assert(pthread_create(&blocking_tid, NULL, blocking_pull_worker, &blocking_job) == 0);
	struct timespec close_delay = {0, 40000000L};
	nanosleep(&close_delay, NULL);
	logos_vault_blocking_count_close(&blocking_stream);
	assert(pthread_join(blocking_tid, NULL) == 0);
	assert(blocking_job.code == LOGOS_VAULT_OK && !blocking_job.has);
	logos_vault_cancel_trigger(blocking_tok);
	logos_vault_cancel_close(&blocking_tok);

	logos_vault_maybe_nodes_stream_t maybe_stream = {0};
	assert(logos_vault_maybe_nodes(&maybe_stream, &err) == LOGOS_VAULT_OK);
	logos_vault_opt_Node_t maybe_item = {0};
	assert(logos_vault_maybe_nodes_next(&maybe_stream, &maybe_item, &has, &err) == LOGOS_VAULT_OK);
	assert(has && !maybe_item.present);
	assert(logos_vault_maybe_nodes_next(&maybe_stream, &maybe_item, &has, &err) == LOGOS_VAULT_OK);
	assert(has && maybe_item.present && strcmp(maybe_item.value.label.data, "present") == 0);
	logos_vault_opt_Node_free(&maybe_item);
	assert(logos_vault_maybe_nodes_next(&maybe_stream, &maybe_item, &has, &err) == LOGOS_VAULT_OK);
	assert(!has);
	logos_vault_maybe_nodes_close(&maybe_stream);

	logos_vault_token_t zero_tok = {0};
	logos_vault_checked_count_stream_t cs = {0};
	assert(logos_vault_checked_count(zero_tok, 5, 3, &cs, &err) == LOGOS_VAULT_OK);
	int32_t cval = 0;
	assert(logos_vault_checked_count_next(&cs, &cval, &has, &err) == LOGOS_VAULT_OK && has && cval == 10);
	assert(logos_vault_checked_count_next(&cs, &cval, &has, &err) == LOGOS_VAULT_OK && has && cval == 20);
	assert(logos_vault_checked_count_next(&cs, &cval, &has, &err) == LOGOS_VAULT_ERR_GO);
	assert(err.message != NULL && strstr(err.message, "stopped at target") != NULL);
	logos_vault_error_clear(&err);
	logos_vault_checked_count_close(&cs);

	printf("C11_E2E_OK\n");
	return 0;
}
`

	for _, mode := range []string{"shared", "static"} {
		t.Run(mode, func(t *testing.T) {
			outDir := filepath.Join(t.TempDir(), "cbind")
			bindCmd := exec.CommandContext(t.Context(), logos, "bind", "-target", "c", "-format", mode, "-o", outDir, ".")
			bindCmd.Dir = modDir
			if out, err := bindCmd.CombinedOutput(); err != nil {
				t.Fatalf("logos bind -target c -format %s failed: %v\n%s", mode, err, out)
			}

			mainC := filepath.Join(t.TempDir(), "main.c")
			if err := os.WriteFile(mainC, []byte(cHarness), 0o666); err != nil {
				t.Fatal(err)
			}
			exe := filepath.Join(t.TempDir(), "runner")
			var args []string
			args = append(args,
				"-std=c11", "-Wall", "-Wextra", "-Werror", "-Wpedantic",
				"-I", filepath.Join(outDir, "include"),
				mainC,
				filepath.Join(outDir, "src", "logos_vault.c"),
			)
			if mode == "shared" {
				libDir := filepath.Join(outDir, "lib")
				args = append(args, "-L", libDir, "-llogosvault", "-Wl,-rpath,"+libDir, "-lpthread", "-lm", "-o", exe)
			} else {
				args = append(args, filepath.Join(outDir, "lib", "liblogosvault.a"), "-lpthread", "-ldl", "-lm", "-o", exe)
			}
			compile := exec.CommandContext(t.Context(), cc, args...)
			if out, err := compile.CombinedOutput(); err != nil {
				t.Fatalf("C compile (%s) failed: %v\n%s", mode, err, out)
			}
			runExe := exec.CommandContext(t.Context(), exe)
			out, err := runExe.CombinedOutput()
			if err != nil || !strings.Contains(string(out), "C11_E2E_OK") {
				t.Fatalf("C runner (%s) failed: err=%v\n%s", mode, err, out)
			}
		})
	}
}

func TestCCodegenUnionNoneVariantCompiles(t *testing.T) {
	const src = `package p

type None struct{}

type Value struct{ X string }

type Outcome interface{}

func Echo(o Outcome) Outcome { return o }
`
	imports := importer.Default()
	bound := checkSource(t, imports, src)
	facts, err := parseLogosFacts([]byte("logos-facts 3\nunionmember Outcome 0000 example.com/p.None\nunionmember Outcome 0001 example.com/p.Value\n"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := extractNativeSchema(bound, sourceImporter{imports, bound}, map[string]*logosPkgFacts{bound.Path(): facts}, "")
	if err != nil {
		t.Fatal(err)
	}
	art := generateCBindings(s)
	header := string(art.Header)
	source := string(art.Source)
	if n := strings.Count(header, "LOGOS_P_OUTCOME_NONE = 0"); n != 1 {
		t.Fatalf("LOGOS_P_OUTCOME_NONE definition count = %d, want 1:\n%s", n, header)
	}
	for _, want := range []string{"LOGOS_P_OUTCOME_NONE_2 = 1", "LOGOS_P_OUTCOME_VALUE = 2"} {
		if !strings.Contains(header, want) {
			t.Errorf("C header missing %q:\n%s", want, header)
		}
	}
	if n := strings.Count(source, "case LOGOS_P_OUTCOME_NONE_2:"); n < 2 {
		t.Errorf("C source NONE_2 case count = %d, want at least 2 (free and codec):\n%s", n, source)
	}
	if !strings.Contains(source, "out->tag = (logos_p_Outcome_tag_t)LOGOS_P_OUTCOME_NONE_2;") {
		t.Errorf("C source missing codec decode assignment %q:\n%s", "out->tag = (logos_p_Outcome_tag_t)LOGOS_P_OUTCOME_NONE_2;", source)
	}
	if !strings.Contains(source, "\nLOGOS_C_EXPORT int32_t logos_p_echo(") {
		t.Errorf("public companion callable is not explicitly exported:\n%s", source)
	}
	if strings.Contains(source, "LOGOS_C_EXPORT int32_t logos_p_call(") || strings.Contains(source, "LOGOS_C_EXPORT static") {
		t.Errorf("implementation symbols are explicitly exported:\n%s", source)
	}
	cc, err := exec.LookPath("cc")
	if err != nil {
		t.Skip("no C compiler on PATH")
	}
	dir := t.TempDir()
	for name, data := range map[string][]byte{art.HeaderName: art.Header, art.SourceName: art.Source} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o666); err != nil {
			t.Fatal(err)
		}
	}
	runBindSubprocess(t, dir, cc, "-std=c11", "-Wall", "-Wextra", "-Werror", "-O2", "-c", filepath.Join(dir, art.SourceName), "-o", filepath.Join(dir, "companion.o"))
	cppArt := generateCppBindings(s)
	for name, data := range map[string][]byte{cppArt.HeaderName: cppArt.Header, cppArt.CHeaderName: cppArt.CHeader} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o666); err != nil {
			t.Fatal(err)
		}
	}
	mainCpp := filepath.Join(dir, "main.cpp")
	if err := os.WriteFile(mainCpp, []byte("#include \"logos_p.hpp\"\nint main() { logos::p::None n; (void)n; return 0; }\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	cxx, err := exec.LookPath("c++")
	if err != nil {
		cxx, err = exec.LookPath("g++")
	}
	if err != nil {
		t.Skip("no C++ compiler on PATH")
	}
	runBindSubprocess(t, dir, cxx, "-std=c++20", "-Wall", "-Wextra", "-Werror", "-fsyntax-only", "-I", dir, mainCpp)
}

func TestZeroWireSizeSliceCountLimit(t *testing.T) {
	const src = `package p

type Empty struct{}

type Envelope struct {
	Items []Empty
	Tag   uint8
}

func EchoEmpty(xs []Empty) []Empty { return xs }
func EchoEnvelope(e Envelope) Envelope { return e }
`
	imports := importer.Default()
	bound := checkSource(t, imports, src)
	s, err := extractNativeSchema(bound, imports, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	bridgeBytes, err := generateNativeBridge(s)
	if err != nil {
		t.Fatal(err)
	}
	typecheckStrippedNativeBridge(t, imports, bound, bridgeBytes)
	if !strings.Contains(string(bridgeBytes), `if n > 1048576 {`) {
		t.Fatalf("native bridge missing unconditional empty-element slice count limit:\n%s", bridgeBytes)
	}

	cArt := generateCBindings(s)
	if !strings.Contains(string(cArt.Source), "if (n > 1048576u) return false;") {
		t.Fatalf("C codec missing empty-element slice count limit:\n%s", cArt.Source)
	}
	cppArt := generateCppBindings(s)
	if !strings.Contains(string(cppArt.Header), "if (n > 1048576u) return false;") {
		t.Fatalf("C++ codec missing empty-element slice count limit:\n%s", cppArt.Header)
	}
	rustArt := generateRustBindings(s, "source")
	if !strings.Contains(string(rustArt.LibRs), "if n > 1_048_576 {") {
		t.Fatalf("Rust codec missing empty-element slice count limit:\n%s", rustArt.LibRs)
	}

	cc, err := exec.LookPath("cc")
	if err != nil {
		t.Skip("no C compiler on PATH")
	}
	dir := t.TempDir()
	for name, data := range map[string][]byte{cArt.HeaderName: cArt.Header, cArt.SourceName: cArt.Source} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o666); err != nil {
			t.Fatal(err)
		}
	}
	driver := filepath.Join(dir, "driver.c")
	driverSrc := `#include <assert.h>
#include <stdint.h>
#include <string.h>
#include "` + cArt.HeaderName + `"

static int mode = 0;

int32_t logos_p_call(int32_t op_id, uint64_t token, const uint8_t *in_ptr, size_t in_len,
                     uint8_t *scratch_ptr, size_t scratch_cap, uint8_t **out_ptr, size_t *out_len) {
	(void)op_id; (void)token; (void)in_ptr; (void)in_len; (void)scratch_cap;
	if (mode == 0) {
		uint32_t huge = 0x7fffffffu;
		memcpy(scratch_ptr, &huge, 4);
		*out_ptr = scratch_ptr;
		*out_len = 4;
		return LOGOS_P_OK;
	}
	uint32_t ok_count = 3u;
	memcpy(scratch_ptr, &ok_count, 4);
	*out_ptr = scratch_ptr;
	*out_len = 4;
	return LOGOS_P_OK;
}
void logos_p_free(uint8_t *ptr, size_t len) { (void)ptr; (void)len; }
uint64_t logos_p_token_new(void) { return 1; }
void logos_p_token_cancel(uint64_t t) { (void)t; }
void logos_p_token_close(uint64_t t) { (void)t; }
int32_t logos_p_handle_release(uint64_t id, int32_t tid) { (void)id; (void)tid; return 0; }
int32_t logos_p_stream_next(uint64_t id, uint8_t *sp, size_t sc, uint8_t **op, size_t *ol) {
	(void)id; (void)sp; (void)sc; (void)op; (void)ol; return 1;
}
int32_t logos_p_stream_close(uint64_t id) { (void)id; return 0; }

int main(void) {
	logos_p_slice_Empty_t in_empty = {NULL, 0};
	logos_p_slice_Empty_t out = {NULL, 0};
	logos_p_error_t err = {0};

	mode = 0;
	int32_t rc = logos_p_echo_empty(in_empty, &out, &err);
	assert(rc == LOGOS_P_ERR_WIRE);
	assert(out.data == NULL && out.len == 0);
	logos_p_error_clear(&err);

	mode = 1;
	rc = logos_p_echo_empty(in_empty, &out, &err);
	assert(rc == LOGOS_P_OK);
	assert(out.len == 3);
	logos_p_slice_Empty_free(&out);
	logos_p_error_clear(&err);
	return 0;
}
`
	if err := os.WriteFile(driver, []byte(driverSrc), 0o666); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "driver")
	runBindSubprocess(t, dir, cc, "-std=c11", "-Wall", "-Wextra", "-Werror", "-O2",
		filepath.Join(dir, cArt.SourceName), driver, "-o", bin)
	runBindSubprocess(t, dir, bin)
}

func TestCTypeNameDedupesBeyondFirstCollision(t *testing.T) {
	cg := &cGen{p: "x", typeNames: map[string]string{
		"slice:one": "x_slice_i64_t",
		"slice:two": "x_slice_i64_2_t",
	}}
	got := cg.cTypeName(&bindType{Kind: kindSlice, Key: "slice:three", Elem: &bindType{Kind: kindInt64, Key: "int64"}})
	if got != "x_slice_i64_3_t" {
		t.Fatalf("third colliding C slice typedef = %q, want x_slice_i64_3_t", got)
	}
}
