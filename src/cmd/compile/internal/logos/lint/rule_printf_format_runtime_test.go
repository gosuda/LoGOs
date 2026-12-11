// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lint

import (
	"slices"
	"testing"
)

type printfFinding struct {
	line    uint
	message string
}

func assertPrintfFindings(t *testing.T, src string, want ...printfFinding) {
	t.Helper()
	in := check(t, KindLgo, "x.lgo", src)
	var got []printfFinding
	for _, r := range Run(in) {
		if r.Rule == printfFormat.ID {
			got = append(got, printfFinding{r.Pos.Line(), r.Message})
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("printf findings = %v, want %v", got, want)
	}
}

func TestPrintfFormatCheckedCalls(t *testing.T) {
	const src = `package p

import (
	"fmt"
	"log"
)

type printer struct{ Sprintf func(string) string }
type Logger = *log.Logger

func f(v any, l Logger?) {
	_ = fmt.Sprintf("%d", 1)
	switch fmt := v.(type) {
	case printer:
		_ = fmt.Sprintf("%d")
	}
	var fn func(printer) string = fmt => fmt.Sprintf("%d")
	_ = fn
	const if false {
		_ = fmt.Sprintf("%d")
	}
	l?.Printf("%d")
	l?.Printf("%d", 1)
	scope defer l?.Printf("%s", fmt.Sprintf("%x"))
}
`
	assertPrintfFindings(t, src,
		printfFinding{22, "(*log.Logger).Printf format %d reads arg #1, but call has 0 args"},
		printfFinding{24, "fmt.Sprintf format %x reads arg #1, but call has 0 args"})
}

func TestPrintfFormatPerInstanceAndIteration(t *testing.T) {
	const src = `package p

import (
	"comptime"
	. "fmt"
	"log"
)

type Point struct { X, Y int }
type Empty struct{}

func Shape[T any](v T, l *log.Logger) {
	const format = "%d" + " %s"
	const for _, f := range comptime.Fields[T]() {
		_ = Sprintf(format, 1)
		_ = f.Name
	}
	const if comptime.IsStruct[T]() {
		l.Printf(format, 1)
	}
}

func NotInstantiated[T any](v T) {
	const if comptime.IsStruct[T]() {
		_ = Sprintf("%d")
	}
}

func Concrete() {
	const for _, f := range comptime.Fields[Empty]() {
		_ = Sprintf("%d")
		_ = f.Name
	}
}

func use(l *log.Logger) {
	Shape(Point{}, l)
	Shape(struct{ X int }{}, l)
	Shape(Empty{}, l)
}

type Custom struct { X int }

func (Custom) Format(s State, _ rune) { Fprint(s, "custom") }

func FormatSomeInstances[T any](v T) {
	const if !comptime.IsStruct[T]() {
		_ = Sprintf("%J", v)
	}
}

func checkInstances() {
	FormatSomeInstances(Custom{})
	FormatSomeInstances(Point{})
	FormatSomeInstances(0)
}


type Mixed struct { Good Custom; Bad int }

func FormatSomeIterations(v Mixed) {
	const for _, f := range comptime.Fields[Mixed]() {
		_ = Sprintf("%J", v.[f])
	}
}
`
	assertPrintfFindings(t, src,
		printfFinding{15, "fmt.Sprintf format %s reads arg #2, but call has 1 arg"},
		printfFinding{19, "(*log.Logger).Printf format %s reads arg #2, but call has 1 arg"},
		printfFinding{48, "fmt.Sprintf format %J has unknown verb J"},
		printfFinding{63, "fmt.Sprintf format %J has unknown verb J"})
}
