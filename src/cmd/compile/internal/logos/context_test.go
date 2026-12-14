// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package logos

import (
	"errors"
	"strings"
	"testing"

	"cmd/compile/internal/syntax"
)

const contextServiceSrc = `package p

import "context"

type Secret struct {
	Token string
}

type Config struct {
	Addr string
	Key  Secret
}

type Service struct {
	cfg  Config
	name string
}

func NewService(cfg Config) *Service {
	return &Service{cfg: cfg, name: "built-by-newservice"}
}

func (s *Service) Start(ctx context.Context) error {
	if s.name == "" {
		return errServiceMissing
	}
	return nil
}

func (s *Service) Stop() error {
	s.name = "stopped-by-stop"
	return nil
}
`

const contextStoreSrc = `package q

import "context"

type Options struct {
	Addr string
}

type Store struct {
	opts Options
	tag  string
}

func Open(opts Options) *Store {
	return &Store{opts: opts, tag: "opened-by-open"}
}

func (s *Store) Get(ctx context.Context, key string) (string, error) {
	if key == "" {
		return "", errStoreEmpty
	}
	return s.tag, nil
}

func (s *Store) Close() error {
	s.tag = "closed-by-close"
	return nil
}
`

func parseContextFile(t *testing.T, name, src string, mode syntax.Mode) *syntax.File {
	t.Helper()
	base := syntax.NewFileBase(name)
	file, err := syntax.Parse(base, strings.NewReader(src), func(err error) { t.Fatalf("parse: %v", err) }, nil, mode)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return file
}

func contextJoined(t *testing.T, name, src, symbol string, mode syntax.Mode) string {
	t.Helper()
	file := parseContextFile(t, name, src, mode)
	lines, err := ContextLines([]*syntax.File{file}, symbol)
	if err != nil {
		t.Fatalf("ContextLines: %v", err)
	}
	return strings.Join(lines, "\n")
}

func TestContextLgoService(t *testing.T) {
	out := contextJoined(t, "service.lgo", contextServiceSrc, "Service", syntax.LogosMode)
	for _, want := range []string{
		"type Service struct",
		"NewService(cfg Config)",
		"Start(ctx context.Context)",
		"Stop()",
		"type Config struct",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("context lacks %q:\n%s", want, out)
		}
	}
	for _, banned := range []string{
		"built-by-newservice",
		"stopped-by-stop",
		"type Secret struct",
	} {
		if strings.Contains(out, banned) {
			t.Errorf("context must not contain %q:\n%s", banned, out)
		}
	}
}

func TestContextGoStore(t *testing.T) {
	out := contextJoined(t, "store.go", contextStoreSrc, "Store", 0)
	for _, want := range []string{
		"type Store struct",
		"Open(opts Options)",
		"Get(ctx context.Context, key string)",
		"Close()",
		"type Options struct",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("context lacks %q:\n%s", want, out)
		}
	}
	for _, banned := range []string{
		"opened-by-open",
		"closed-by-close",
	} {
		if strings.Contains(out, banned) {
			t.Errorf("context must not contain %q:\n%s", banned, out)
		}
	}
}

func TestContextUnknownSymbol(t *testing.T) {
	file := parseContextFile(t, "service.lgo", contextServiceSrc, syntax.LogosMode)
	_, err := ContextLines([]*syntax.File{file}, "Missing")
	if err == nil {
		t.Fatal("ContextLines succeeded for unknown symbol")
	}
	want := "logos context: p has no symbol Missing"
	if err.Error() != want {
		t.Fatalf("error = %q, want %q", err.Error(), want)
	}
}

func TestContextUndeclaredSymbolIsUnknown(t *testing.T) {
	const src = `package u

type Service struct {
	name string
}

func Load(path string) (*Service, error) {
	return nil, nil
}

func Map[T any](xs []T, keep func(T) bool) []T {
	return xs
}
`
	for _, tc := range []struct {
		file    string
		mode    syntax.Mode
		src     string
		symbols []string
	}{
		{"u.go", 0, src, []string{"string", "error", "T"}},
		{"u.lgo", syntax.LogosMode, src + "\nfunc Find(key string) Entry? {\n\treturn nil\n}\n", []string{"string", "error", "T", "Entry"}},
	} {
		file := parseContextFile(t, tc.file, tc.src, tc.mode)
		for _, symbol := range tc.symbols {
			lines, err := ContextLines([]*syntax.File{file}, symbol)
			got, ok := errors.AsType[*UnknownSymbolError](err)
			if !ok || got.Pkg != "u" || got.Symbol != symbol || lines != nil {
				t.Errorf("%s#%s: lines = %q, err = %v; want unknown symbol %s in u", tc.file, symbol, lines, err, symbol)
			}
		}
	}
}

func TestContextNonTypeSymbolHasNoMentioners(t *testing.T) {
	const src = `package c

const T = 3

func Map[T any](xs []T) []T {
	return xs
}
`
	for _, tc := range []struct {
		file string
		mode syntax.Mode
	}{{"c.go", 0}, {"c.lgo", syntax.LogosMode}} {
		out := contextJoined(t, tc.file, src, "T", tc.mode)
		if !strings.Contains(out, "const T = 3") || strings.Contains(out, "Map") {
			t.Errorf("%s#T: context must hold only the const declaration:\n%s", tc.file, out)
		}
	}
}

func TestContextVarHidesFunctionBodies(t *testing.T) {
	const goSrc = `package v

type Handler func(code int) string

var Route = func(code int) string {
	return "route-body"
}

var Routes = map[string]Handler{
	"a": func(code int) string { return "routes-body" },
}
`
	const lgoSrc = goSrc + `
var Pick func(n int) string = n => "pick-body"

var Check func(n int) bool = n => {
	return n > len("check-body")
}
`
	for _, tc := range []struct {
		file   string
		mode   syntax.Mode
		src    string
		symbol string
		decl   string
	}{
		{"v.go", 0, goSrc, "Route", "var Route = func(code int) string"},
		{"v.go", 0, goSrc, "Routes", "var Routes = map[string]Handler{"},
		{"v.lgo", syntax.LogosMode, lgoSrc, "Route", "var Route = func(code int) string"},
		{"v.lgo", syntax.LogosMode, lgoSrc, "Routes", "var Routes = map[string]Handler{"},
		{"v.lgo", syntax.LogosMode, lgoSrc, "Pick", "var Pick func(n int) string = n =>"},
		{"v.lgo", syntax.LogosMode, lgoSrc, "Check", "var Check func(n int) bool = n =>"},
	} {
		out := contextJoined(t, tc.file, tc.src, tc.symbol, tc.mode)
		if !strings.Contains(out, tc.decl) {
			t.Errorf("%s#%s: context lacks %q:\n%s", tc.file, tc.symbol, tc.decl, out)
		}
		if strings.Contains(out, "-body") {
			t.Errorf("%s#%s: context must not contain a function body:\n%s", tc.file, tc.symbol, out)
		}
	}
}

func TestContextConstFunctionAndInterpolation(t *testing.T) {
	const src = `package v

type Count int
const func Twice(n Count) Count { return 2 * n }
var Label = $"answer {func() int { return 1337 }()}"
`
	for _, name := range []string{"Twice", "Count"} {
		out := contextJoined(t, "v.lgo", src, name, syntax.LogosMode)
		if !strings.Contains(out, "const func Twice(n Count) Count") || strings.Contains(out, "return") {
			t.Errorf("%s: want the constant function signature only: %s", name, out)
		}
	}
	if out := contextJoined(t, "v.lgo", src, "Label", syntax.LogosMode); strings.Contains(out, "1337") {
		t.Errorf("interpolation exposed a function body: %s", out)
	}
}

func TestContextInterpolationKeepsTextAndOnlyParsedSignatures(t *testing.T) {
	const src = `package v

var Time = $"{{time}}\t\"{prefix}{func() int { return hidden() }()} ms\" {apply(n => hidden(n))}"
var Size = $"{count; func() int { return hidden() }()} bytes"
`
	for _, tc := range []struct{ name, want string }{
		{"Time", `$"{{time}}\t\"{prefix}{func() int {…}()} ms\" {apply(n => …)}"`},
		{"Size", `$"{count} bytes"`},
	} {
		out := contextJoined(t, "v.lgo", src, tc.name, syntax.LogosMode)
		if !strings.Contains(out, tc.want) || strings.Contains(out, "hidden") {
			t.Errorf("%s: want %s without body text, got %s", tc.name, tc.want, out)
		}
	}
}

func TestContextFuncSymbol(t *testing.T) {
	out := contextJoined(t, "service.lgo", contextServiceSrc, "NewService", syntax.LogosMode)
	if !strings.Contains(out, "NewService(cfg Config)") {
		t.Errorf("context lacks func signature:\n%s", out)
	}
	if strings.Contains(out, "built-by-newservice") {
		t.Errorf("context must not contain body text:\n%s", out)
	}
}

func TestContextLineCap(t *testing.T) {
	for _, methods := range []int{0, 96, 97, 150} {
		var b strings.Builder
		b.WriteString("package big\n\ntype Big struct {\n\tid int\n}\n")
		for range methods {
			b.WriteString("func (b *Big) M() {}\n")
		}
		file := parseContextFile(t, "big.lgo", b.String(), syntax.LogosMode)
		lines, err := ContextLines([]*syntax.File{file}, "Big")
		if err != nil {
			t.Fatalf("ContextLines: %v", err)
		}
		if want := min(3+methods, 100); len(lines) != want {
			t.Fatalf("methods = %d: lines = %d, want %d", methods, len(lines), want)
		}
	}
}
