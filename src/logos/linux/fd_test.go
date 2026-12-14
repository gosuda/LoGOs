// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build linux && !android && (amd64 || arm64)

package linux

import (
	"errors"
	"internal/testenv"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// pipe returns the read end of a new pipe and closes the write end. The
// caller owns the read end. No cleanup closes it: once closed, the number
// may belong to someone else.
func pipe() (int, error) {
	var p [2]int
	if err := syscall.Pipe2(p[:], syscall.O_CLOEXEC); err != nil {
		return -1, err
	}
	syscall.Close(p[1])
	return p[0], nil
}

func testPipe(t *testing.T) int {
	t.Helper()
	n, err := pipe()
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// fdFlags returns the descriptor flags of n from fcntl(F_GETFD), or the
// error when n is not open.
func fdFlags(n int) (uintptr, error) {
	r, _, errno := syscall.Syscall(syscall.SYS_FCNTL, uintptr(n), syscall.F_GETFD, 0)
	if errno != 0 {
		return 0, errno
	}
	return r, nil
}

func isOpen(n int) bool {
	_, err := fdFlags(n)
	return err == nil
}

func TestZeroFD(t *testing.T) {
	var fd FD
	if fd.Valid() {
		t.Fatal("zero FD is valid")
	}
	if err := Close(&fd); err != nil {
		t.Fatalf("Close of none: %v", err)
	}
	if calls, _, err := traceCase(t, "none"); len(calls) != 0 || err != "nil" {
		t.Fatalf("traced Close of none: calls %v, %s; want none, nil", calls, err)
	}
}

func TestOwnRange(t *testing.T) {
	for _, n := range []int{0, 1, 1<<31 - 1} {
		fd, err := Own(n)
		if err != nil || !fd.Valid() || fd.Int() != n {
			t.Fatalf("Own(%d): valid %t, %v", n, fd.Valid(), err)
		}
		if got := Release(&fd); got != n || fd.Valid() {
			t.Fatalf("Release after Own(%d) = %d, valid %t", n, got, fd.Valid())
		}
	}
	for _, n := range []int{-1, -1 << 31, 1 << 31, 1<<32 - 1, 1 << 32} {
		fd, err := Own(n)
		arg, ok := err.(*ArgError)
		if !ok || *arg != (ArgError{Op: "Own", Arg: "n"}) || fd.Valid() {
			t.Fatalf("Own(%d): valid %t, %v; want none, n argument error", n, fd.Valid(), err)
		}
	}
}

func TestClose(t *testing.T) {
	r := testPipe(t)
	fd, err := Own(r)
	if err != nil {
		t.Fatal(err)
	}
	if err := Close(&fd); err != nil || fd.Valid() || isOpen(r) {
		t.Fatalf("Close: %v, valid %t, open %t", err, fd.Valid(), isOpen(r))
	}

	r = testPipe(t)
	if fd, err = Own(r); err != nil {
		t.Fatal(err)
	}
	syscall.Close(r)
	if err := Close(&fd); err != syscall.EBADF || fd.Valid() {
		t.Fatalf("Close of a closed number: %v, valid %t; want EBADF, none", err, fd.Valid())
	}

	calls, n, errText := traceCase(t, "close")
	if len(calls) != 1 || calls[0].nr != syscall.SYS_CLOSE || calls[0].args[0] != uint64(n) || calls[0].ret != 0 || errText != "nil" {
		t.Fatalf("traced Close of %d: calls %v, %s; want one close of %d returning 0", n, calls, errText, n)
	}
}

func TestRelease(t *testing.T) {
	r := testPipe(t)
	fd, err := Own(r)
	if err != nil {
		t.Fatal(err)
	}
	if n := Release(&fd); n != r || fd.Valid() || !isOpen(r) {
		t.Fatalf("Release = %d, valid %t, open %t; want %d, none, open", n, fd.Valid(), isOpen(r), r)
	}
	if err := os.NewFile(uintptr(r), "pipe").Close(); err != nil || isOpen(r) {
		t.Fatalf("closing the released number: %v, open %t", err, isOpen(r))
	}
	if calls, n, errText := traceCase(t, "release"); len(calls) != 0 || n < 0 || errText != "nil" {
		t.Fatalf("traced Own, Move, Int, Release = %d, %s: calls %v; want no call", n, errText, calls)
	}
}

func TestMove(t *testing.T) {
	r := testPipe(t)
	src, err := Own(r)
	if err != nil {
		t.Fatal(err)
	}
	dst := Move(&src)
	if src.Valid() || !dst.Valid() || dst.Int() != r {
		t.Fatalf("Move: src valid %t, dst valid %t", src.Valid(), dst.Valid())
	}
	none := Move(&src)
	if src.Valid() || none.Valid() {
		t.Fatalf("Move of none: src valid %t, result valid %t", src.Valid(), none.Valid())
	}
	if err := Close(&dst); err != nil {
		t.Fatal(err)
	}
}

func TestNonePanics(t *testing.T) {
	for name, use := range map[string]func(*FD){
		"Int":     func(fd *FD) { fd.Int() },
		"Release": func(fd *FD) { Release(fd) },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if got := recover(); got != "linux: FD holds no descriptor" {
					t.Fatalf("panic %v", got)
				}
			}()
			var fd FD
			use(&fd)
		})
	}
}

// TestCopyDiagnostics runs go vet on testdata/copy and requires a copylocks
// report on each line marked want and on no other line.
func TestCopyDiagnostics(t *testing.T) {
	file := filepath.Join("testdata", "copy", "copy.go")
	src, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var want []int
	for i, line := range strings.Split(string(src), "\n") {
		if strings.HasSuffix(line, "// want") {
			want = append(want, i+1)
		}
	}
	gotool, err := testenv.GoTool()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), gotool, "vet", "-copylocks", "./testdata/copy")
	out, err := cmd.CombinedOutput()
	if exit, ok := errors.AsType[*exec.ExitError](err); !ok || exit.ExitCode() != 1 {
		t.Fatalf("go vet: %v\n%s", err, out)
	}
	var got []int
	for _, m := range regexp.MustCompile(`copy\.go:(\d+):\d+: `).FindAllStringSubmatch(string(out), -1) {
		line, _ := strconv.Atoi(m[1])
		got = append(got, line)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("go vet reported lines %v, want %v\n%s", got, want, out)
	}
}

// TestOwnershipSequences applies random sequences of Own, Move, Release
// and Close to pipe descriptors held in four slots. In the model each
// descriptor has one owner, a slot or the released list, and fcntl(F_GETFD)
// must find exactly the modeled descriptors open.
func TestOwnershipSequences(t *testing.T) {
	for seed := range uint64(64) {
		var slots [4]FD
		var held [4]int // model: descriptor of each slot, -1 for none
		var released []int
		seen := map[int]bool{}
		check := func(step int) {
			t.Helper()
			open := map[int]bool{}
			for i := range slots {
				if held[i] >= 0 {
					open[held[i]] = true
				}
				if slots[i].Valid() != (held[i] >= 0) || held[i] >= 0 && slots[i].Int() != held[i] {
					t.Fatalf("seed %d step %d: slot %d valid %t, model %d", seed, step, i, slots[i].Valid(), held[i])
				}
			}
			for _, n := range released {
				open[n] = true
			}
			for n := range seen {
				if isOpen(n) != open[n] {
					t.Fatalf("seed %d step %d: descriptor %d open %t, model %t", seed, step, n, isOpen(n), open[n])
				}
			}
		}
		for i := range held {
			held[i] = -1
		}
		r := rand.New(rand.NewPCG(seed, 1))
		for step := range 64 {
			i, j := r.IntN(len(slots)), r.IntN(len(slots))
			switch r.IntN(5) {
			case 0:
				if held[i] < 0 {
					n := testPipe(t)
					seen[n] = true
					var err error
					if slots[i], err = Own(n); err != nil {
						t.Fatal(err)
					}
					held[i] = n
				}
			case 1:
				if held[j] < 0 {
					slots[j] = Move(&slots[i])
					held[i], held[j] = -1, held[i]
				}
			case 2:
				if held[i] >= 0 {
					released = append(released, Release(&slots[i]))
					held[i] = -1
				}
			case 3:
				if err := Close(&slots[i]); err != nil {
					t.Fatalf("seed %d step %d: Close: %v", seed, step, err)
				}
				held[i] = -1
			case 4:
				if len(released) > 0 {
					syscall.Close(released[0])
					released = released[1:]
				}
			}
			check(step)
		}
		for i := range slots {
			Close(&slots[i])
			held[i] = -1
		}
		for _, n := range released {
			syscall.Close(n)
		}
		released = nil
		check(64)
	}
}
