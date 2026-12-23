// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package logos

import (
	"errors"
	"internal/testenv"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"cmd/compile/internal/syntax"
	"cmd/compile/internal/types2"
)

// platformSpanSource is the shape of test/logos/run/region_list.lgo that
// broke the eject text: a for-post statement assigning a field read to a
// pointer variable whose declared type forces a MustNonNil check. The
// post statement has no terminator, so a span scanner that eats the loop
// brace wraps the body into the check call.
const platformSpanSource = `package main

type node struct {
	next *node
	v    int
}

func mk[T any]() *T {
	return new(T)
}

func f() {
	head := mk[node]()
	tail := head
	for i := 0; i < 2; i++ {
		n := mk[node]()
		tail.next = n
		tail = n
	}
	tail.next = head
	for h := head.next; h != head; h = h.next {
		_ = h.v
	}
}
`

// TestPlatformSpanEnclosesOperand lowers the for-post shape and asserts
// the lowered text parses and each MustNonNil wrapper encloses exactly
// its recorded operand.
func TestPlatformSpanEnclosesOperand(t *testing.T) {
	path := filepath.Join(t.TempDir(), "platform_span.lgo")
	if err := os.WriteFile(path, []byte(platformSpanSource), 0666); err != nil {
		t.Fatal(err)
	}
	var perrs []error
	f, err := syntax.ParseFile(path, func(err error) { perrs = append(perrs, err) }, nil, syntax.CheckBranches|syntax.LogosMode)
	if err != nil {
		t.Fatal(errors.Join(append(perrs, err)...))
	}
	info := &types2.Info{
		Defs:       make(map[*syntax.Name]types2.Object),
		Uses:       make(map[*syntax.Name]types2.Object),
		Types:      make(map[syntax.Expr]types2.TypeAndValue),
		Selections: make(map[*syntax.SelectorExpr]*types2.Selection),
		Scopes:     make(map[syntax.Node]*types2.Scope),
	}
	var cerrs []error
	conf := types2.Config{
		Error: func(err error) {
			if types2.LogosWarnOnly(err) {
				return
			}
			cerrs = append(cerrs, err)
		},
		Logos: true,
	}
	data := []byte(platformSpanSource)
	files := []*syntax.File{f}
	src := map[*syntax.File][]byte{f: data}
	pkg, _ := conf.Check("main", files, info)
	if err := errors.Join(cerrs...); err != nil {
		t.Fatalf("type check: %v", err)
	}
	_, edits := Lower(pkg, info, files, src)
	out, err := ApplyEdits(data, f.Pos().FileBase(), edits[f])
	if err != nil {
		t.Fatalf("ApplyEdits: %v", err)
	}
	reparseLowered(t, "platform_span.lgo", out)
	text := string(out)
	for _, want := range []string{`MustNonNil(n, "*main.node", &`, `MustNonNil(h.next, "*main.node", &`} {
		if !strings.Contains(text, want) {
			t.Errorf("lowered text misses %q:\n%s", want, text)
		}
	}
	for _, bad := range []string{"MustNonNil(n {", "MustNonNil(h.next {"} {
		if strings.Contains(text, bad) {
			t.Errorf("lowered text wraps past its operand %q:\n%s", bad, text)
		}
	}
}

const platformCommaOkSource = `package main

import (
	"fmt"
	"strings"
)

type Holder struct {
	q *int
	m map[int]*int
}

type node struct{ next *node }

func mk[T any]() *T { return new(T) }
func useN(p *node) {}

var calls int

func key(k int) int {
	calls++
	return k
}

func lookup(k int) {
	p := mk[Holder]()
	n := 42
	p.m = map[int]*int{1: &n}
	v := new(int)
	before := v
	var ok bool
	defer func() {
		if r := recover(); r != nil {
			if v != before || ok {
				panic("store before check")
			}
			panic(r)
		}
	}()
	defer func() {
		v, ok = p.m[key(recover().(int))]
		fmt.Println(*v, ok, calls)
	}()
	panic(k)
}

func expectGuard(run func()) {
	defer func() {
		r := recover()
		if !strings.Contains(fmt.Sprint(r), "logos: nil from Go value stored into non-nil") {
			panic(fmt.Sprintf("missing nil guard: %v", r))
		}
	}()
	run()
}

func main() {
	lookup(1)
	expectGuard(func() { lookup(2) })
	fmt.Println("lookups", calls)
	expectGuard(func() {
		p := mk[Holder]()
		w := new(int)
		w = p.q
		fmt.Println(w)
	})
	g := mk[node]()
	expectGuard(func() { useN(g.next) })
	expectGuard(func() { useN(mk[node]().next) })
	fmt.Println("guarded")
}
`

func TestPlatformCommaOkKeepsTwoResults(t *testing.T) {
	testenv.MustHaveGoBuild(t)
	testenv.MustHaveExec(t)
	logosTool := wasmLogos(t)
	dir := t.TempDir()
	for name, contents := range map[string]string{
		"go.mod":   "module example.com/platform\n\ngo 1.27\n",
		"main.lgo": platformCommaOkSource,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	run := func(t *testing.T, dir, tool string, args ...string) string {
		t.Helper()
		cmd := testenv.Command(t, tool, args...)
		cmd.Dir = dir
		cmd.Env = append(archDiffEnv(cmd, runtime.GOOS, runtime.GOARCH), "GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=local", "GOWORK=off")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s %v: %v\n%s", tool, args, err, out)
		}
		return string(out)
	}
	for _, mode := range []string{"native", "ejected"} {
		t.Run(mode, func(t *testing.T) {
			work, tool := dir, logosTool
			if mode == "ejected" {
				work = filepath.Join(t.TempDir(), "out")
				run(t, dir, logosTool, "eject", "-o", work)
				tool = testenv.GoToolPath(t)
			}
			const want = "42 true 1\nlookups 2\nguarded\n"
			if got := run(t, work, tool, "run", "-p=1", "-buildvcs=false", "."); got != want {
				t.Fatalf("lookup and guard results: got %q, want %q", got, want)
			}
		})
	}
}

func TestPlatformTryCgoKeepsTwoResults(t *testing.T) {
	src := []byte("package main\nimport \"C\"\nfunc f() error {\nvar p *C.int = new(C.int)\np = C.getptr(0)?\n_ = p\nreturn nil\n}\nfunc g() { q, _ := C.getptr(0); _ = q }\n")
	generated := []byte("package main\ntype _Ctype_int int32\nfunc _Cfunc_getptr(_Ctype_int) *_Ctype_int { return nil }\n")
	base := syntax.NewFileBase("main.lgo")
	file := ejectParse(t, base, src, syntax.LogosMode|syntax.CheckBranches)
	cgo := ejectParse(t, syntax.NewFileBase("_cgo_gotypes.go"), generated, 0)
	files := []*syntax.File{cgo, file}
	info := &types2.Info{
		Types:      make(map[syntax.Expr]types2.TypeAndValue),
		Instances:  make(map[*syntax.Name]types2.Instance),
		Defs:       make(map[*syntax.Name]types2.Object),
		Uses:       make(map[*syntax.Name]types2.Object),
		Implicits:  make(map[syntax.Node]types2.Object),
		Selections: make(map[*syntax.SelectorExpr]*types2.Selection),
		Scopes:     make(map[syntax.Node]*types2.Scope),
	}
	conf := types2.Config{Logos: true, LogosUnions: true}
	types2.LogosEnableCgo(&conf)
	pkg, err := conf.Check("example.com/platformtrycgo", files, info)
	if err != nil {
		t.Fatal(err)
	}
	_, edits := Lower(pkg, info, files, map[*syntax.File][]byte{file: src, cgo: generated})
	out, err := ApplyEdits(src, base, edits[file])
	if err != nil {
		t.Fatal(err)
	}
	text := string(out)
	if n := strings.Count(text, "C.getptr("); n != 2 {
		t.Errorf("lowered text has %d occurrences of %q, want 2:\n%s", n, "C.getptr(", text)
	}
	for _, want := range []string{
		"p, _logos_e0 = _logos_site0_check(func(_logos_site0_a0 C.int) (*C.int, _logos_site0_error) { v0, v1 := C.getptr(_logos_site0_a0); return v0, v1 }(0))",
		"type _logos_site0_error = error",
		"(v0 T0, v1 T1) (T0, T1)",
		"q, _ := C.getptr(0)",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("lowered text missing %q:\n%s", want, text)
		}
	}
}
