// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package logos

import (
	"bytes"
	"internal/testenv"
	"os"
	"path/filepath"
	"testing"

	"cmd/compile/internal/syntax"
)

func checkSpreadProgram(t *testing.T, source, want string) {
	t.Helper()
	data := []byte(source)
	base := syntax.NewFileBase("spread.lgo")
	file := ejectParse(t, base, data, syntax.CheckBranches|syntax.LogosMode)
	pkg, info := ejectCheck(t, file)
	changed, edits := Lower(pkg, info, []*syntax.File{file}, map[*syntax.File][]byte{file: data})
	if !changed {
		t.Fatal("Lower reported no change for spread source")
	}
	var lowered bytes.Buffer
	if _, err := syntax.Fprint(&lowered, file, 0); err != nil {
		t.Fatal(err)
	}
	ejected, err := ApplyEdits(data, base, edits[file])
	if err != nil {
		t.Fatal(err)
	}
	for _, result := range []struct {
		name string
		code []byte
	}{{"lowered", lowered.Bytes()}, {"ejected", ejected}} {
		t.Run(result.name, func(t *testing.T) {
			ejectParse(t, syntax.NewFileBase(result.name+".go"), result.code, 0)
			testenv.MustHaveGoBuild(t)
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "main.go"), result.code, 0600); err != nil {
				t.Fatal(err)
			}
			cmd := testenv.Command(t, testenv.GoToolPath(t), "run", "main.go")
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "GOPROXY=off", "GOTOOLCHAIN=local")
			got, err := cmd.CombinedOutput()
			if err != nil || string(got) != want {
				t.Fatalf("spread program: %v, got %q, want %q\n%s", err, got, want, result.code)
			}
		})
	}
}

func TestSpreadSourceEvaluatedOnce(t *testing.T) {
	checkSpreadProgram(t, `package main

type State struct {
	A int
	B int
}

var calls int

func get() State {
	calls++
	return State{A: 1, B: 2}
}

func build() State {
	return State{A: 9, ..get()}
}

func main() {
	v := build()
	println(v.A, v.B, calls)
}
`, "9 2 1\n")
}

func TestSpreadNoSurvivors(t *testing.T) {
	checkSpreadProgram(t, `package main

type State struct {
	A int
	B int
}

func build(s State) State {
	return State{B: 3, ..s}
}

func main() {
	v := build(State{A: 11, B: 7})
	println(v.A, v.B)
}
`, "11 3\n")
}
