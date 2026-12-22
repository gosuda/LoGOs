// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package logos

import (
	"bytes"
	"encoding/json"
	"internal/platform"
	"internal/testenv"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type diagJSONRecord struct {
	SchemaVersion string `json:"schema_version"`
	Severity      string `json:"severity"`
	RuleID        string `json:"rule_id"`
	File          string `json:"file"`
	Span          struct {
		StartLine  int `json:"start_line"`
		StartCol   int `json:"start_col"`
		EndLine    int `json:"end_line"`
		EndCol     int `json:"end_col"`
		ByteOffset int `json:"byte_offset"`
		ByteLen    int `json:"byte_len"`
	} `json:"span"`
	Message string `json:"message"`
}

func writeTestFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func testLogosEnv(cmdArgs []string) []string {
	return append(cmdArgs, "GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=local", "GOFLAGS=-buildvcs=false")
}

// TestErrdeferPromotedNoWholeOuterCopyRace verifies that deferred promoted
// method calls project only the selected receiver field (or keep an address
// until method-value binding) and never read unrelated outer container fields
// concurrently, both natively and in ejected Go, for accessible and foreign
// unexported embeddings.
func TestErrdeferPromotedNoWholeOuterCopyRace(t *testing.T) {
	if !platform.RaceDetectorSupported(runtime.GOOS, runtime.GOARCH) {
		t.Skipf("race detector not supported on %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	if runtime.GOOS != "darwin" {
		testenv.MustHaveCGO(t)
	}
	testenv.MustHaveGoBuild(t)
	testenv.MustHaveExec(t)
	logosTool := wasmLogos(t)
	goTool := testenv.GoToolPath(t)

	root := t.TempDir()
	writeTestFiles(t, root, map[string]string{
		"libmod/go.mod": "module example.com/libmod\n\ngo 1.27\n",
		"libmod/priv/priv.lgo": `package priv

type e struct{ N int }

func (x e) M() error { _ = x.N; return nil }

type i interface{ IM() error }

type ie int

func (x ie) IM() error { _ = int(x); return nil }

type H struct {
	e
	Pad [128]byte
}

type HI struct {
	i
	Pad [128]byte
}

func NewHI() HI { return HI{i: ie(1)} }

type Outer struct {
	H   H
	Pad [128]byte
}
`,
		"libmod/lib/lib.lgo": `package lib

import (
	"io"

	"example.com/libmod/priv"
)

type E struct{ N int }

func (e E) M() error { _ = e.N; return nil }

type I interface{ IM() error }

type IE int

func (e IE) IM() error { _ = int(e); return nil }

type H struct {
	E
	Pad [128]byte
}

type HI struct {
	I
	Pad [128]byte
}

func NewHI() HI { return HI{I: IE(1)} }

type Outer struct {
	H   H
	Pad [128]byte
}

//logos:allow(slop::discarded_error)
func RunValDeferTry(h *H) error { defer (*h).M()?; return nil }

func RunValPtrLogos(h *H) (err error) { errdefer h.M()?; return io.EOF }

func RunIfLogos(h *HI) (err error) { errdefer h.IM()?; return io.EOF }

func RunFieldValLogos(o *Outer) (err error) { errdefer o.H.M()?; return io.EOF }

//logos:allow(slop::discarded_error)
func RunPrivValDeferTry(h *priv.H) error { defer (*h).M()?; return nil }

func RunPrivValPtrLogos(h *priv.H) (err error) { errdefer h.M()?; return io.EOF }

func RunPrivIfLogos(h *priv.HI) (err error) { errdefer h.IM()?; return io.EOF }

func pass(h *priv.HI) *priv.HI { return h }

func RunPrivIfCallLogos(h *priv.HI) (err error) { errdefer pass(h).IM()?; return io.EOF }

func RunPrivFieldValLogos(o *priv.Outer) (err error) { errdefer o.H.M()?; return io.EOF }
`,
		"caller/go.mod": "module example.com/caller\n\ngo 1.27\n\nrequire example.com/libmod v0.0.0\n\nreplace example.com/libmod v0.0.0 => ../libmod\n",
		"caller/main.go": `package main

import (
	"fmt"

	"example.com/libmod/lib"
	"example.com/libmod/priv"
)

func main() {
	for range 200 {
		{
			var h lib.H
			done := make(chan struct{})
			go func() { h.Pad[0]++; close(done) }()
			_ = lib.RunValDeferTry(&h)
			<-done
		}
		{
			var h lib.H
			done := make(chan struct{})
			go func() { h.Pad[0]++; close(done) }()
			_ = lib.RunValPtrLogos(&h)
			<-done
		}
		{
			h := lib.NewHI()
			done := make(chan struct{})
			go func() { h.Pad[0]++; close(done) }()
			_ = lib.RunIfLogos(&h)
			<-done
		}
		{
			var o lib.Outer
			done := make(chan struct{})
			go func() { o.H.Pad[0]++; close(done) }()
			_ = lib.RunFieldValLogos(&o)
			<-done
		}
		{
			var h priv.H
			done := make(chan struct{})
			go func() { h.Pad[0]++; close(done) }()
			_ = lib.RunPrivValDeferTry(&h)
			<-done
		}
		{
			var h priv.H
			done := make(chan struct{})
			go func() { h.Pad[0]++; close(done) }()
			_ = lib.RunPrivValPtrLogos(&h)
			<-done
		}
		{
			h := priv.NewHI()
			done := make(chan struct{})
			go func() { h.Pad[0]++; close(done) }()
			_ = lib.RunPrivIfLogos(&h)
			<-done
		}
		{
			h := priv.NewHI()
			done := make(chan struct{})
			go func() { h.Pad[0]++; close(done) }()
			_ = lib.RunPrivIfCallLogos(&h)
			<-done
		}
		{
			var o priv.Outer
			done := make(chan struct{})
			go func() { o.H.Pad[0]++; close(done) }()
			_ = lib.RunPrivFieldValLogos(&o)
			<-done
		}
	}
	fmt.Println("ok")
}
`,
	})

	// Native -race run.
	cmd := testenv.Command(t, logosTool, "run", "-race", "-p=1", ".")
	cmd.Dir = filepath.Join(root, "caller")
	cmd.Env = testLogosEnv(archDiffEnv(cmd, runtime.GOOS, runtime.GOARCH))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("native -race failed: %v\n%s", err, out)
	}
	if strings.TrimSpace(string(out)) != "ok" {
		t.Fatalf("native -race output = %q, want ok", out)
	}

	// Eject libmod and run -race with plain go.
	ejectDir := filepath.Join(root, "libmod", "out")
	ecmd := testenv.Command(t, logosTool, "eject", "-o", ejectDir)
	ecmd.Dir = filepath.Join(root, "libmod")
	ecmd.Env = testLogosEnv(archDiffEnv(ecmd, runtime.GOOS, runtime.GOARCH))
	if eout, err := ecmd.CombinedOutput(); err != nil {
		t.Fatalf("logos eject failed: %v\n%s", err, eout)
	}

	ejectedGoMod := "module example.com/caller\n\ngo 1.27\n\nrequire (\n\texample.com/libmod v0.0.0\n\tgithub.com/gosuda/loGos/rt v0.0.0\n)\n\nreplace (\n\texample.com/libmod v0.0.0 => ../libmod/out\n\tgithub.com/gosuda/loGos/rt v0.0.0 => ../libmod/out/_logos_deps/rt\n)\n"
	if err := os.WriteFile(filepath.Join(root, "caller", "go.mod"), []byte(ejectedGoMod), 0o644); err != nil {
		t.Fatal(err)
	}
	gcmd := testenv.Command(t, goTool, "run", "-race", "-p=1", ".")
	gcmd.Dir = filepath.Join(root, "caller")
	gcmd.Env = testLogosEnv(archDiffEnv(gcmd, runtime.GOOS, runtime.GOARCH))
	gout, err := gcmd.CombinedOutput()
	if err != nil {
		t.Fatalf("ejected -race failed: %v\n%s", err, gout)
	}
	if strings.TrimSpace(string(gout)) != "ok" {
		t.Fatalf("ejected -race output = %q, want ok", gout)
	}
}

// TestErrdeferPromotedJSONDiagnostics checks that SPEC:318 refusals emit
// positioned Section 14 JSON records with severity forbid, the exact rule_id,
// source file, non-empty span pointing at the call callee, and a clean message.
func TestErrdeferPromotedJSONDiagnostics(t *testing.T) {
	testenv.MustHaveGoBuild(t)
	testenv.MustHaveExec(t)
	logosTool := wasmLogos(t)

	root := t.TempDir()
	writeTestFiles(t, root, map[string]string{
		"go.mod": "module example.com/diagcheck\n\ngo 1.27\n",
		"hidden/hidden.lgo": `package hidden

type token struct{}

func New() token { return token{} }
`,
		"main.lgo": `package main

import (
	"io"
	tm "time"

	"example.com/diagcheck/hidden"
)

type I interface{ IM(string) error }
type E int

func (E) IM(string) error { return nil }

type Mid struct{ I }
type Outer struct{ *Mid }

type V struct{ N int }

func (V) GenM[T any](v T) error { return nil }

type HPtr struct{ *V }
type HVal struct{ V }

func dur() tm.Duration { return tm.Second }

func badIfacePtr() (err error) {
	h := Outer{&Mid{E(1)}}
	errdefer h.IM("x")?
	return io.EOF
}

func badHidden() (err error) {
	h := HPtr{&V{1}}
	errdefer h.GenM(hidden.New())?
	return io.EOF
}

func badShadowTypeParam[T any](x T) (err error) {
	h := HVal{}
	{
		type T = any
		_ = T(nil)
		errdefer h.GenM(x)?
	}
	return io.EOF
}

func badShadowAlias(tm int) (err error) {
	h := HVal{}
	errdefer h.GenM(dur())?
	return io.EOF
}

func (V) Pair[A, B any](v B) error { return nil }

func badPartial(h HVal) (err error) {
	errdefer h.Pair[int](hidden.New())?
	return io.EOF
}

//logos:allow(slop::discarded_error)
func main() {
	_ = badIfacePtr()
	_ = badHidden()
	_ = badShadowTypeParam[int](1)
	_ = badShadowAlias(0)
}
`,
	})

	cmd := testenv.Command(t, logosTool, "build", "--json-diagnostics", "-p=1", ".")
	cmd.Dir = root
	cmd.Env = testLogosEnv(archDiffEnv(cmd, runtime.GOOS, runtime.GOARCH))
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err == nil {
		t.Fatalf("expected logos build --json-diagnostics to fail, succeeded with stdout=%q stderr=%q", stdout.String(), stderr.String())
	}

	var recs []diagJSONRecord
	for _, line := range strings.Split(strings.TrimSpace(stderr.String()), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var r diagJSONRecord
		if uerr := json.Unmarshal([]byte(line), &r); uerr != nil {
			t.Fatalf("invalid JSON diagnostic line %q: %v", line, uerr)
		}
		recs = append(recs, r)
	}

	want := []struct {
		rule   string
		line   int
		col    int
		callee string
		substr string
	}{
		{"correctness::errdefer_promoted_iface_ptr", 29, 11, "h.IM", "deferred promoted interface method IM through an embedded pointer"},
		{"correctness::errdefer_promoted_unspellable", 35, 11, "h.GenM", "deferred promoted generic method GenM has an inferred type argument"},
		{"correctness::errdefer_promoted_unspellable", 44, 12, "h.GenM", "deferred promoted generic method GenM has an inferred type argument"},
		{"correctness::errdefer_promoted_unspellable", 51, 11, "h.GenM", "deferred promoted generic method GenM has an inferred type argument"},
		{"correctness::errdefer_promoted_unspellable", 58, 11, "h.Pair[int]", "deferred promoted generic method Pair has an inferred type argument"},
	}
	if len(recs) != len(want) {
		t.Fatalf("got %d JSON diagnostics, want %d\nstderr:\n%s", len(recs), len(want), stderr.String())
	}
	src, err := os.ReadFile(filepath.Join(root, "main.lgo"))
	if err != nil {
		t.Fatal(err)
	}
	for i, w := range want {
		got := recs[i]
		if got.SchemaVersion != "1.0" {
			t.Errorf("diag[%d]: schema_version = %q, want 1.0", i, got.SchemaVersion)
		}
		if got.Severity != "forbid" {
			t.Errorf("diag[%d]: severity = %q, want forbid", i, got.Severity)
		}
		if got.RuleID != w.rule {
			t.Errorf("diag[%d]: rule_id = %q, want %q", i, got.RuleID, w.rule)
		}
		if !strings.HasSuffix(got.File, "main.lgo") {
			t.Errorf("diag[%d]: file = %q, want suffix main.lgo", i, got.File)
		}
		if got.Span.StartLine != w.line || got.Span.StartCol != w.col {
			t.Errorf("diag[%d]: start = %d:%d, want %d:%d", i, got.Span.StartLine, got.Span.StartCol, w.line, w.col)
		}
		offset, size := got.Span.ByteOffset, got.Span.ByteLen
		if got.Span.EndLine != w.line || got.Span.EndCol != w.col+len(w.callee) || size != len(w.callee) ||
			offset < 0 || offset > len(src)-size || string(src[offset:offset+size]) != w.callee {
			t.Errorf("diag[%d]: span = %+v, want complete callee %q", i, got.Span, w.callee)
		}
		if !strings.Contains(got.Message, w.substr) {
			t.Errorf("diag[%d]: message = %q, want substring %q", i, got.Message, w.substr)
		}
		if strings.HasPrefix(got.Message, "[") || strings.Contains(got.Message, "main.lgo:") {
			t.Errorf("diag[%d]: message should not carry file or bracket prefix: %q", i, got.Message)
		}
	}
}
