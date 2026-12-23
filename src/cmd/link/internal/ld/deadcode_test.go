// Copyright 2020 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ld

import (
	"bytes"
	"fmt"
	"internal/testenv"
	"os"
	"path/filepath"
	"testing"
)

var deadcodeTests = []struct {
	src      string
	pos, neg []string // positive and negative patterns
}{
	{"reflectcall", nil, []string{"main.T.M"}},
	{"typedesc", nil, []string{"type:main.T"}},
	{"ifacemethod", nil, []string{"main.T.M"}},
	{"ifacemethod2", []string{"main.T.M"}, nil},
	{"ifacemethod3", []string{"main.S.M"}, nil},
	{"ifacemethod4", nil, []string{"main.T.M"}},
	{"ifacemethod5", []string{"main.S.M"}, nil},
	{"ifacemethod6", []string{"main.S.M"}, []string{"main.S.N"}},
	{"ifacemethod7", []string{" -> main.S.M"}, []string{"main.S.N"}},
	{"ifacemethod8", []string{
		" -> main.S.M",
		" -> main.S.N",
		" -> main.branch <ReflectMethod>",
		" -> main.reassigned <ReflectMethod>",
		" -> main.alias <ReflectMethod>",
		" -> main.captured <ReflectMethod>",
		" -> main.indexed <ReflectMethod>",
		" -> main.called <ReflectMethod>",
	}, nil},
	{"ifacemethod9", []string{" -> main.S.M", " -> main.S.N"}, nil},
	{"ifacemethod10", []string{"main.S.Run"}, nil},
	{"structof_funcof", []string{"main.S.M"}, []string{"main.S.N"}},
	{"globalmap", []string{"main.small", "main.effect"},
		[]string{"main.large"}},
	{"reflectindirect", []string{"main.Target.KeepLocal", "main.Target.KeepGlobal", "main.Target.KeepLit", "main.Target.KeepTable"}, []string{"main.Dead.Unused", "main.Target.hidden"}},
	{"reflectindexed", []string{"main.Target.KeepFirst", "main.Target.KeepSecond", "main.Target.KeepThird"}, []string{"main.Target.hidden"}},
	{"reflectdirect", []string{"main.Target.Wanted"}, []string{"main.Target.Unrelated"}},
}

func checkDeadcode(t *testing.T, out []byte, positive, negative []string) {
	t.Helper()
	for _, pos := range positive {
		if !bytes.Contains(out, []byte(pos+"\n")) {
			t.Errorf("%s should be reachable. Output:\n%s", pos, out)
		}
	}
	for _, neg := range negative {
		if bytes.Contains(out, []byte(neg+"\n")) {
			t.Errorf("%s should not be reachable. Output:\n%s", neg, out)
		}
	}
}

func TestDeadcode(t *testing.T) {
	testenv.MustHaveGoBuild(t)
	t.Parallel()

	tmpdir := t.TempDir()

	for _, test := range deadcodeTests {
		t.Run(test.src, func(t *testing.T) {
			t.Parallel()
			src := filepath.Join("testdata", "deadcode", test.src+".go")
			exe := filepath.Join(tmpdir, test.src+".exe")
			cmd := testenv.Command(t, testenv.GoToolPath(t), "build", "-ldflags=-dumpdep", "-o", exe, src)
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("%v: %v:\n%s", cmd.Args, err, out)
			}
			checkDeadcode(t, out, test.pos, test.neg)
		})
	}
}

func TestDeadcodeExec(t *testing.T) {
	testenv.MustHaveGoBuild(t)
	testenv.MustHaveExec(t)
	t.Parallel()

	tmpdir := t.TempDir()

	for _, test := range deadcodeTests {
		src := test.src
		switch src {
		case "reflectindirect", "reflectindexed", "reflectdirect", "ifacemethod7", "ifacemethod8", "ifacemethod9", "ifacemethod10":
		default:
			continue
		}
		for _, inline := range []bool{true, false} {
			name := src
			if !inline {
				name += "_noinline"
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()

				file := filepath.Join("testdata", "deadcode", src+".go")
				exe := filepath.Join(tmpdir, name+".exe")

				args := []string{"build", "-o", exe}
				if !inline {
					args = append(args, "-gcflags=-l", "-ldflags=-dumpdep")
				}
				args = append(args, file)

				cmd := testenv.Command(t, testenv.GoToolPath(t), args...)
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("%v: %v:\n%s", cmd.Args, err, out)
				}
				if !inline {
					checkDeadcode(t, out, test.pos, test.neg)
				}
				var runArgs []string
				if src == "ifacemethod8" || src == "ifacemethod9" {
					runArgs = []string{"N"}
				}
				out, err = testenv.Command(t, exe, runArgs...).CombinedOutput()
				if err != nil {
					t.Fatalf("%s: %v:\n%s", exe, err, out)
				}
				if string(out) != "ok\n" {
					t.Errorf("%s: output %q, want %q", exe, out, "ok\n")
				}
			})
		}
	}
}

func TestDeadcodeSavedReflect(t *testing.T) {
	testenv.MustHaveGoBuild(t)
	testenv.MustHaveExec(t)
	t.Parallel()
	common, err := os.ReadFile(filepath.Join("testdata", "deadcode", "savedreflect.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, accessor := range []struct{ method, argType, arg string }{
		{"Method", "int", "index"},
		{"MethodByName", "string", "name"},
	} {
		for _, form := range []struct{ name, source string }{
			{"local", `
func lookup(v reflect.Value, index int, name string) reflect.Value {
	saved := reflect.Value.%[1]s
	return saved(v, %[3]s)
}`},
			{"package", `
var saved = reflect.Value.%[1]s

func lookup(v reflect.Value, index int, name string) reflect.Value {
	return saved(v, %[3]s)
}`},
			{"table", `
var table = []struct {
	saved func(reflect.Value, %[2]s) reflect.Value
}{{saved: reflect.Value.%[1]s}}

func lookup(v reflect.Value, index int, name string) reflect.Value {
	return table[0].saved(v, %[3]s)
}`},
		} {
			t.Run(form.name+"/"+accessor.method, func(t *testing.T) {
				t.Parallel()
				src := filepath.Join(t.TempDir(), "main.go")
				program := fmt.Appendf(common[:len(common):len(common)], form.source, accessor.method, accessor.argType, accessor.arg)
				if err := os.WriteFile(src, program, 0666); err != nil {
					t.Fatal(err)
				}
				checkSavedReflect(t, src)
			})
		}
	}
}

func checkSavedReflect(t *testing.T, src string) {
	t.Helper()
	for _, inline := range []bool{true, false} {
		name := "default"
		if !inline {
			name = "noinline"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			exe := filepath.Join(t.TempDir(), "main.exe")
			args := []string{"build", "-ldflags=-dumpdep", "-o", exe}
			if !inline {
				args = append(args, "-gcflags=-l")
			}
			args = append(args, src)
			cmd := testenv.Command(t, testenv.GoToolPath(t), args...)
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("%v: %v:\n%s", cmd.Args, err, out)
			}
			reachable := false
			for line := range bytes.Lines(out) {
				_, dst, ok := bytes.Cut(line, []byte(" -> "))
				if !ok {
					continue
				}
				dst, _, _ = bytes.Cut(bytes.TrimSpace(dst), []byte(" <"))
				if string(dst) == "main.sample.Keep" {
					reachable = true
				}
			}
			if !reachable {
				t.Errorf("main.sample.Keep should be reachable. Output:\n%s", out)
			}
			out, err = testenv.Command(t, exe, "Keep").CombinedOutput()
			if err != nil {
				t.Fatalf("%s: %v:\n%s", exe, err, out)
			}
			if string(out) != "savedreflect: ok 17\n" {
				t.Errorf("%s: output %q, want %q", exe, out, "savedreflect: ok 17\n")
			}
		})
	}
}
