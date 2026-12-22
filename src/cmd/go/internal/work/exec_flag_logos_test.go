// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package work

import (
	"encoding/hex"
	"fmt"
	"internal/testenv"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"cmd/go/internal/cache"
)

func runFlagDriver(args []string) error {
	f, err := os.OpenFile("flag-probes", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = f.WriteString("x")
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	link := slices.Contains(args, "-Wl,--probe")
	if link == slices.Contains(args, "-c") || slices.Contains(args, "--target=B") ||
		slices.Contains(args, "-DREJECT") || slices.Contains(args, "--prefix=two") {
		fmt.Fprintln(os.Stderr, "unknown argument")
	} else if link {
		return fmt.Errorf("undefined reference to main")
	}
	return nil
}

func positiveFlagDecision(t *testing.T) cache.ActionID {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(os.Getenv("GOCACHE"), "*", "*-a"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		var id cache.ActionID
		name := strings.TrimSuffix(filepath.Base(path), "-a")
		if len(name) != hex.EncodedLen(len(id)) {
			continue
		}
		if _, err := hex.Decode(id[:], []byte(name)); err != nil {
			t.Fatal(err)
		}
		if decision, _, err := cache.GetBytes(cache.Default(), id); err == nil && string(decision) == "true" {
			return id
		}
	}
	t.Fatal("no persisted positive decision")
	return cache.ActionID{}
}

func (b *Builder) checkFlag(t *testing.T, args []string, flag string, want bool) {
	t.Helper()
	if got := b.gccSupportsFlag(args, flag); got != want {
		t.Errorf("%q %s: got %v, want %v", args, flag, got, want)
	}
}

func checkFlagProbes(t *testing.T, want int) {
	t.Helper()
	probes, err := os.ReadFile("flag-probes")
	if err != nil {
		t.Fatal(err)
	}
	if len(probes) != want {
		t.Errorf("got %d driver probes, want %d", len(probes), want)
	}
	if err := os.Remove("flag-probes"); err != nil {
		t.Fatal(err)
	}
}

func TestGccFlagInvocation(t *testing.T) {
	if dir := os.Getenv("GO_TEST_FLAG_CACHE"); dir == "" || dir != os.Getenv("GOCACHE") {
		dir := t.TempDir()
		cmd := testenv.Command(t, testenv.Executable(t), "-test.run=^TestGccFlagInvocation$")
		cmd.Env = append(cmd.Environ(), "GO_TEST_FLAG_CACHE="+dir, "GOCACHE="+dir,
			"GOCACHEPROG=", "GOENV=off", "GODEBUG=", "GOROOT="+testenv.GOROOT(t),
			"GORACE="+os.Getenv("GORACE")+" atexit_sleep_ms=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("flag probe subprocess: %v\n%s", err, out)
		}
		return
	}
	f := newGccIDFixture(t, "")
	t.Setenv("GO_TEST_FLAG_DRIVER", "1")
	t.Setenv("CGO_CFLAGS", "-DACCEPT")
	t.Setenv("CGO_LDFLAGS", "-DACCEPT")
	cc := []string{f.driver, "--prefix=two words", "--target=A"}
	t.Run("malformed", func(t *testing.T) {
		f.builder().checkFlag(t, cc, "-fdecision", true)
		if err := cache.PutBytes(cache.Default(), positiveFlagDecision(t), []byte("true?")); err != nil {
			t.Fatal(err)
		}
		f.builder().checkFlag(t, cc, "-fdecision", true)
		f.builder().checkFlag(t, cc, "-fdecision", true)
		checkFlagProbes(t, 2)
	})
	for _, tc := range []struct {
		name, flag, env string
		other           []string
	}{
		{"target", "-ftarget", "", []string{f.driver, "--prefix=two words", "--target=B"}},
		{"boundary", "-fboundary", "", []string{f.driver, "--prefix=two", "words", "--target=A"}},
		{"compile", "-fprobe", "CGO_CFLAGS", cc},
		{"link", "-Wl,--probe", "CGO_LDFLAGS", cc},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := f.builder()
			sequence := func(builder func() *Builder) {
				for _, accept := range []bool{true, false, true} {
					args, mode := cc, "-DACCEPT"
					if !accept {
						args, mode = tc.other, "-DREJECT"
					}
					if tc.env != "" {
						t.Setenv(tc.env, mode)
					}
					builder().checkFlag(t, args, tc.flag, accept)
				}
			}
			sequence(func() *Builder { return b })
			sequence(f.builder)
			checkFlagProbes(t, 2)
		})
	}
	t.Run("concurrent", func(t *testing.T) {
		b := f.builder()
		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() { b.checkFlag(t, cc, "-fparallel", true) })
		}
		wg.Wait()
		checkFlagProbes(t, 1)
	})
	t.Run("retry", func(t *testing.T) {
		b := f.builder()
		if _, ok := b.gccCompilerID(f.driver); !ok {
			t.Fatal("cannot prime compiler identity")
		}
		if err := os.Rename(f.driver, f.driver+".away"); err != nil {
			t.Fatal(err)
		}
		b.checkFlag(t, cc, "-fretry", false)
		if err := os.Rename(f.driver+".away", f.driver); err != nil {
			t.Fatal(err)
		}
		b.checkFlag(t, cc, "-fretry", true)
		f.builder().checkFlag(t, cc, "-fretry", true)
		checkFlagProbes(t, 1)
	})
}
