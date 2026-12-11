// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lint

import (
	"internal/testenv"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// printfProbe gives the vet diagnostic and an optional lint override.
type printfProbe struct {
	name string
	src  string
	vet  string // empty means vet stays silent
	lint *string
}

func printfProbeFile(i int) string {
	return "probe" + strings.Repeat("0", 2-len(itoa(i))) + itoa(i) + ".go"
}

func itoa(i int) string {
	if i < 10 {
		return string(rune('0' + i))
	}
	return string(rune('0'+i/10)) + string(rune('0'+i%10))
}

var printfProbes = []printfProbe{
	{
		name: "missingArg",
		src: `package probe

import (
	"fmt"
	"os"
)

func probe00() {
	fmt.Fprintf(os.Stdout, "%d %s", 1)
}
`,
		vet: "fmt.Fprintf format %s reads arg #2, but call has 1 arg",
	},
	{
		name: "noArgs",
		src: `package probe

import "fmt"

func probe01() {
	_ = fmt.Sprintf("%d")
}
`,
		vet: "fmt.Sprintf format %d reads arg #1, but call has 0 args",
	},
	{
		name: "extraArgs",
		src: `package probe

import "fmt"

func probe02() {
	_ = fmt.Sprintf("%d", 1, 2)
}
`,
		vet: "fmt.Sprintf call needs 1 arg but has 2 args",
	},
	{
		name: "unknownVerb",
		src: `package probe

import "fmt"

func probe03() {
	_ = fmt.Sprintf("%h", 1)
}
`,
		vet: "fmt.Sprintf format %h has unknown verb h",
	},
	{
		name: "starMissing",
		src: `package probe

import "fmt"

func probe04() {
	_ = fmt.Sprintf("%*d", 1)
}
`,
		vet: "fmt.Sprintf format %*d reads arg #2, but call has 1 arg",
	},
	{
		name: "indexedMissing",
		src: `package probe

import "fmt"

func probe05() {
	_ = fmt.Sprintf("%[3]d", 1, 2)
}
`,
		vet: "fmt.Sprintf format %[3]d reads arg #3, but call has 2 args",
	},
	{
		name: "wrapOutsideErrorf",
		src: `package probe

import (
	"errors"
	"fmt"
)

func probe06() {
	err := errors.New("boom")
	_ = fmt.Sprintf("%w", err)
}
`,
		vet: "fmt.Sprintf does not support error-wrapping directive %w",
	},
	{
		name: "errorfMissing",
		src: `package probe

import (
	"errors"
	"fmt"
)

func probe07() {
	err := errors.New("boom")
	_ = fmt.Errorf("%w %d", err)
}
`,
		vet: "fmt.Errorf format %d reads arg #2, but call has 1 arg",
	},
	{
		name: "appendfMissing",
		src: `package probe

import "fmt"

func probe08() {
	_ = fmt.Appendf(nil, "%d")
}
`,
		vet: "fmt.Appendf format %d reads arg #1, but call has 0 args",
	},
	{
		name: "logPrintfMissing",
		src: `package probe

import "log"

func probe09() {
	log.Printf("%d %d", 1)
}
`,
		vet: "log.Printf format %d reads arg #2, but call has 1 arg",
	},
	{
		name: "noDirectives",
		src: `package probe

import "fmt"

func probe10() {
	_ = fmt.Sprintf("hello", 1)
}
`,
		vet: "fmt.Sprintf call has arguments but no formatting directives",
	},
	{
		name: "badIndex",
		src: `package probe

import "fmt"

func probe11() {
	_ = fmt.Sprintf("%[0]d", 1)
}
`,
		vet: "fmt.Sprintf format has invalid argument index [0]",
	},
	{
		name: "missingVerb",
		src: `package probe

import "fmt"

func probe12() {
	_ = fmt.Sprintf("%d %", 1)
}
`,
		vet: "fmt.Sprintf format % is missing verb at end of string",
	},
	{
		name: "logFatalfMissing",
		src: `package probe

import "log"

func probe13() {
	log.Fatalf("%d")
}
`,
		vet: "log.Fatalf format %d reads arg #1, but call has 0 args",
	},
	{
		name: "okBasic",
		src: `package probe

import "fmt"

func probe14() {
	fmt.Printf("%d %s", 1, "x")
}
`,
	},
	{
		name: "percentLiteral",
		src: `package probe

import "fmt"

func probe15() {
	_ = fmt.Sprintf("100%% %d", 1)
}
`,
	},
	{
		name: "indexedOk",
		src: `package probe

import "fmt"

func probe16() {
	_ = fmt.Sprintf("%[2]d %[1]d", 1, 2)
}
`,
	},
	{
		name: "indexedExtraIgnored",
		src: `package probe

import "fmt"

func probe17() {
	_ = fmt.Sprintf("%[1]d", 1, 2)
}
`,
	},
	{
		name: "starOk",
		src: `package probe

import "fmt"

func probe18() {
	_ = fmt.Sprintf("%*d", 3, 1)
}
`,
	},
	{
		name: "errorfOk",
		src: `package probe

import (
	"errors"
	"fmt"
)

func probe19() {
	err := errors.New("boom")
	_ = fmt.Errorf("wrap: %w", err)
}
`,
	},
	{
		name: "appendfOk",
		src: `package probe

import "fmt"

func probe20() {
	_ = fmt.Appendf(nil, "%d", 1)
}
`,
	},
	{
		name: "logOk",
		src: `package probe

import "log"

func probe21() {
	log.Printf("%d", 1)
}
`,
	},
	{
		name: "dots",
		src: `package probe

import "fmt"

func probe22() {
	xs := []any{1, "x"}
	_ = fmt.Sprintf("%d %s", xs...)
}
`,
	},
	{
		name: "fprintfOk",
		src: `package probe

import (
	"fmt"
	"os"
)

func probe23() {
	fmt.Fprintf(os.Stdout, "%d", 1)
}
`,
	},
	{
		name: "precStarOk",
		src: `package probe

import "fmt"

func probe24() {
	_ = fmt.Sprintf("%.*s", 2, "hello")
}
`,
	},
	{
		name: "methodExprMissing",
		src: `package probe

import "log"

func probe25(l *log.Logger) {
	(*log.Logger).Printf(l, "%d")
}
`,
		vet: "(*log.Logger).Printf format %d reads arg #1, but call has 0 args",
	},
	{
		name: "methodExprOk",
		src: `package probe

import "log"

func probe26(l *log.Logger) {
	(*log.Logger).Printf(l, "%d %d", 1, 2)
}
`,
	},
	{
		name: "methodValMissing",
		src: `package probe

import "log"

func probe27(l *log.Logger) {
	p := l.Printf
	p("%d")
}
`,
	},
	{
		name: "methodValOk",
		src: `package probe

import "log"

func probe28(l *log.Logger) {
	p := l.Printf
	p("%d", 1)
}
`,
	},
	{
		name: "fatalfExprMissing",
		src: `package probe

import "log"

func probe29(l *log.Logger) {
	(*log.Logger).Fatalf(l, "%d")
}
`,
		vet: "(*log.Logger).Fatalf format %d reads arg #1, but call has 0 args",
	},
	{
		name: "customVerbOk",
		src: `package probe

import "fmt"

type upper string

func (u upper) Format(st fmt.State, verb rune) {
	fmt.Fprintf(st, "{%s}", string(u))
}

func probe30() {
	_ = fmt.Sprintf("%J", upper("a"))
}
`,
	},
	{
		name: "customVerbWrongType",
		src: `package probe

import "fmt"

func probe31() {
	_ = fmt.Sprintf("%H", 1)
}
`,
		vet: "fmt.Sprintf format %H has unknown verb H",
	},
	{
		name: "missingOperandWithUnknownVerb",
		src: `package probe

import "fmt"

func probe32() {
	_ = fmt.Sprintf("%J")
}
`,
		vet:  "fmt.Sprintf format %J has unknown verb J",
		lint: new("fmt.Sprintf format %J reads arg #1, but call has 0 args"),
	},
	{
		name: "anyVerbOk",
		src: `package probe

import "fmt"

func probe33(v any) {
	_ = fmt.Sprintf("%J", v)
}
`,
	},
	{
		name: "spreadMissingOk",
		src: `package probe

import "fmt"

func probe34(xs []any) {
	_ = fmt.Sprintf("%d", xs...)
}
`,
	},
	{
		name: "doubleIndexUnknown",
		src: `package probe

import "fmt"

func probe35() {
	_ = fmt.Sprintf("%[1][3]d", 1, 2)
}
`,
		vet: "fmt.Sprintf format %[1][ has unknown verb [",
	},
	{
		name: "doubleIndexWidthUnknown",
		src: `package probe

import "fmt"

func probe36() {
	_ = fmt.Sprintf("%[2]3[3]d", 1, 2, 3)
}
`,
		vet: "fmt.Sprintf format %[2]3[ has unknown verb [",
	},
	{
		name: "hugeIndexInvalid",
		src: `package probe

import "fmt"

func probe37() {
	_ = fmt.Sprintf("%[2147483648]d", 1)
}
`,
		vet: "fmt.Sprintf format has invalid argument index [2147483648]",
	},
	{
		name: "indexedPairOk",
		src: `package probe

import "fmt"

func probe38() {
	_ = fmt.Sprintf("%[2]d %[1]d", 1, 2)
}
`,
	},
	{
		name: "indexedThenSequentialOk",
		src: `package probe

import "fmt"

func probe39() {
	_ = fmt.Sprintf("%[1]d %d", 1, 2)
}
`,
	},
	{
		name: "widthStarIndexedOk",
		src: `package probe

import "fmt"

func probe40() {
	_ = fmt.Sprintf("%[2]*d", 0, 3, 1)
}
`,
	},
	{
		name: "precStarIndexedOk",
		src: `package probe

import "fmt"

func probe41() {
	_ = fmt.Sprintf("%[3]*.[2]*[1]f", 1.5, 2, 3)
}
`,
	},
	{
		name: "invalidAlphaIndex",
		src: `package probe

import "fmt"

func probe42() {
	_ = fmt.Sprintf("%[x]d", 1)
}
`,
		vet: "fmt.Sprintf format has invalid argument index [x]",
	},
	{
		name: "hugeOverflowIndex",
		src: `package probe

import "fmt"

func probe43() {
	_ = fmt.Sprintf("%[99999999999999999999]d", 1)
}
`,
		vet: "fmt.Sprintf format has invalid argument index [99999999999999999999]",
	},
	{
		name: "percentIndexedOk",
		src: `package probe

import "fmt"

func probe44() {
	_ = fmt.Sprintf("%[2]%")
}
`,
	},
	{
		name: "widthBeforeIndexedVerb",
		src: `package probe

import "fmt"

func probe45() {
	_ = fmt.Sprintf("%*[3]d")
}
`,
		vet: "fmt.Sprintf format %*[3]d reads arg #1, but call has 0 args",
	},
	{
		name: "boundMethodMissing",
		src: `package probe

import "log"

func probe46(l *log.Logger) {
	l.Printf("%d")
}
`,
		vet: "(*log.Logger).Printf format %d reads arg #1, but call has 0 args",
	},
	{
		name: "boundMethodOK",
		src: `package probe

import "log"

func probe47(l *log.Logger) {
	l.Printf("%d", 1)
}
`,
	},
	{
		name: "definedScalar",
		src: `package probe

import "fmt"

type scalar int

func probe48() string { return fmt.Sprintf("%J", scalar(1)) }
`,
		vet:  "fmt.Sprintf format %J has unknown verb J",
		lint: new(""),
	},
	{
		name: "unusedSpreadLiteral",
		src: `package probe

import "fmt"

func probe49() string { return fmt.Sprintf("ready", []any{1}...) }
`,
		vet: "fmt.Sprintf call has arguments but no formatting directives",
	},
	{
		name: "unsupportedWrapSpread",
		src: `package probe

import "fmt"

func probe50() string { return fmt.Sprintf("%w", []any{1}...) }
`,
		vet: "fmt.Sprintf does not support error-wrapping directive %w",
	},
	{
		name: "spreadSuffixIndex",
		src: `package probe

import "fmt"

func probe51(v []any) { _ = fmt.Sprintf("%v %[0]d", v...) }
`,
		vet: "fmt.Sprintf format has invalid argument index [0]",
	},
	{
		name: "spreadSuffixMalformedIndex",
		src: `package probe

import "fmt"

func probe52(v []any) { _ = fmt.Sprintf("%v %[x]d", v...) }
`,
		vet: "fmt.Sprintf format has invalid argument index [x]",
	},
	{
		name: "spreadSuffixOperandChecksSkipped",
		src: `package probe

import "fmt"

func probe53(v []any) { _ = fmt.Sprintf("%v %[9]*s %J %w", v...) }
`,
	},
}

var vetDiagnosticLine = regexp.MustCompile(`^(probe\d+)\.go:\d+:\d+: (.*)$`)

// TestPrintfFormatAgainstVet checks the diagnostics on the shared Go subset.
// The script test compares lint with vet on ejected Go.
func TestPrintfFormatAgainstVet(t *testing.T) {
	testenv.MustHaveGoBuild(t)
	goBin := filepath.Join(testenv.GOROOT(t), "bin", "go")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module vetprobe\n\ngo 1.27\n"), 0644); err != nil {
		t.Fatal(err)
	}
	for i, p := range printfProbes {
		if err := os.WriteFile(filepath.Join(dir, printfProbeFile(i)), []byte(p.src), 0644); err != nil {
			t.Fatal(err)
		}
	}
	build := exec.Command(goBin, "build", "./...")
	build.Dir = dir
	build.Env = vetProbeEnv()
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("probe module does not build: %v\n%s", err, out)
	}
	vet := exec.Command(goBin, "vet", "-printf", "./...")
	vet.Dir = dir
	vet.Env = vetProbeEnv()
	out, err := vet.CombinedOutput()
	if err == nil && len(out) != 0 {
		t.Fatalf("go vet passed with output:\n%s", out)
	}
	got := make(map[string][]string)
	for _, line := range strings.Split(string(out), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		m := vetDiagnosticLine.FindStringSubmatch(line)
		if m == nil {
			t.Fatalf("unparsed go vet line: %q", line)
		}
		got[m[1]] = append(got[m[1]], m[2])
	}
	for i, p := range printfProbes {
		file := strings.TrimSuffix(printfProbeFile(i), ".go")
		msgs := got[file]
		in := check(t, KindLgo, "x.lgo", p.src)
		var ruleMsgs []string
		for _, r := range Run(in) {
			if r.Rule == "slop::printf_format" {
				ruleMsgs = append(ruleMsgs, r.Message)
			}
		}
		if !slices.Equal(msgs, printfExpected(p.vet)) {
			t.Errorf("%s: go vet diagnostics = %q, want %q", p.name, msgs, p.vet)
		}
		wantLint := p.vet
		if p.lint != nil {
			wantLint = *p.lint
		}
		if !slices.Equal(ruleMsgs, printfExpected(wantLint)) {
			t.Errorf("%s: rule diagnostics = %q, want %q", p.name, ruleMsgs, wantLint)
		}
	}
}

func printfExpected(message string) []string {
	if message == "" {
		return nil
	}
	return []string{message}
}

// vetProbeEnv runs the probe offline with the toolchain under test,
// isolated from the developer's workspace, env file, and flags: an
// inherited GOWORK can exclude the temporary probe module and fail the
// build before the lint is exercised.
func vetProbeEnv() []string {
	out := make([]string, 0, len(os.Environ())+4)
	for _, kv := range os.Environ() {
		if k, _, _ := strings.Cut(kv, "="); k == "GOWORK" || k == "GOENV" || k == "GOFLAGS" {
			continue
		}
		out = append(out, kv)
	}
	return append(out, "GOTOOLCHAIN=local", "GOPROXY=off", "GOWORK=off", "GOENV=off", "GOFLAGS=")
}

// TestPrintfFormatRuleScope checks the registration the rule needs: the
// proposed slop::printf_format ID, the slop group, LoGOs-only scope, and
// the deny default the issue requires.
func TestPrintfFormatRuleScope(t *testing.T) {
	r, ok := Lookup("slop::printf_format")
	if !ok {
		t.Fatal("slop::printf_format is not registered")
	}
	if r.Group != Slop {
		t.Errorf("group = %v, want slop", r.Group)
	}
	if r.Go {
		t.Error("Go = true, want false: go vet owns printf for Go source")
	}
	if r.Check == nil {
		t.Error("Check is nil")
	}
	if got := DefaultPolicy().Level(r.ID, KindLgo); got != Deny {
		t.Errorf("default level = %v, want deny", got)
	}
}

// TestPrintfFormatSilentCases covers what the rule must leave alone: a
// non-constant format (vet's file-version-gated heuristic stays out of
// scope), an unformatted print, a same-named local function (no wrapper
// inference), a silencing directive, and a lowered severity.
func TestPrintfFormatSilentCases(t *testing.T) {
	testenv.MustHaveGoBuild(t)
	silent := []struct {
		name string
		src  string
	}{
		{"nonConstant", "package p\n\nimport \"fmt\"\n\nfunc f(s string) {\n\tfmt.Printf(s, 1)\n}\n"},
		{"unformatted", "package p\n\nimport \"fmt\"\n\nfunc f() {\n\tfmt.Println(\"%d\", 1)\n}\n"},
		{"localWrapper", "package p\n\nimport \"fmt\"\n\nfunc Printf(format string, args ...any) {\n\tfmt.Printf(format, args...)\n}\n\nfunc f() {\n\tPrintf(\"%d\")\n}\n"},
		{"allowed", "package p\n\nimport \"fmt\"\n\nfunc f() {\n\t//logos:allow(slop::printf_format)\n\tfmt.Printf(\"%d\")\n}\n"},
	}
	for _, tc := range silent {
		in := check(t, KindLgo, "x.lgo", tc.src)
		for _, r := range Run(in) {
			if r.Rule == "slop::printf_format" {
				t.Errorf("%s: rule fired unexpectedly: %q", tc.name, r.Message)
			}
		}
	}
	p, err := ParsePolicy([]byte(`{"version":1,"groups":{"slop":"warn"}}`))
	if err != nil {
		t.Fatal(err)
	}
	in := check(t, KindLgo, "x.lgo", "package p\n\nimport \"fmt\"\n\nfunc f() {\n\tfmt.Printf(\"%d\")\n}\n")
	in.Policy = p
	found := false
	for _, r := range Run(in) {
		if r.Rule == "slop::printf_format" {
			found = true
			if r.Severity != Warn {
				t.Errorf("severity = %v, want warn", r.Severity)
			}
		}
	}
	if !found {
		t.Error("rule did not fire under slop=warn")
	}
	const namedConst = "package p\n\nimport \"fmt\"\n\nconst format = \"%d %s\"\n\nfunc f() {\n\tfmt.Printf(format, 1)\n}\n"
	in = check(t, KindLgo, "x.lgo", namedConst)
	found = false
	for _, r := range Run(in) {
		if r.Rule == "slop::printf_format" {
			found = true
		}
	}
	if !found {
		t.Error("rule stayed silent on a named constant format")
	}
}

// TestPrintfFormatStreamsDirectives bounds the allocations of one misuse
// scan: directives parse one at a time into a fixed-size value, so a
// constant with thousands of directives allocates a handful of times no
// matter how long the tail after the first finding is.
func TestPrintfFormatStreamsDirectives(t *testing.T) {
	valid := strings.Repeat("%% ", 2000) + "x"
	c := printfCall{name: "fmt.Sprintf"}
	if msg := c.misuse(valid); msg != "" {
		t.Fatalf("valid format misused: %q", msg)
	}
	if n := testing.AllocsPerRun(100, func() {
		if msg := c.misuse(valid); msg != "" {
			t.Errorf("valid format misused: %q", msg)
		}
	}); n > 10 {
		t.Errorf("clean scan allocated %v times, want at most 10", n)
	}
	early := "%d" + strings.Repeat(" %d", 2000)
	want := "fmt.Sprintf format %d reads arg #1, but call has 0 args"
	if msg := c.misuse(early); msg != want {
		t.Fatalf("misuse = %q, want %q", msg, want)
	}
	if n := testing.AllocsPerRun(100, func() {
		if msg := c.misuse(early); msg != want {
			t.Errorf("misuse = %q, want %q", msg, want)
		}
	}); n > 10 {
		t.Errorf("early-missing scan allocated %v times, want at most 10", n)
	}
}
