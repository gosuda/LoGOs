// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package cache

import (
	"bytes"
	"errors"
	"fmt"
	"internal/testenv"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func TestCompilerOutputSilent(t *testing.T) {
	c, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for i := range 32 {
		if err := PutCompilerOutput(c, dummyID(i), []byte{}); err != nil {
			t.Fatal(err)
		}
	}
	if err := filepath.WalkDir(c.dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			t.Errorf("silent compiles created %s", path)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestCompilerOutputMissingIndex(t *testing.T) {
	c, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	id := dummyID(7)
	stdout := Subkey(id, "stdout")
	link := Subkey(id, "link-stdout")
	shared := []byte("shared output\n")
	if err := PutBytes(c, link, shared); err != nil {
		t.Fatal(err)
	}
	if err := PutBytes(c, id, nil); err != nil {
		t.Fatal(err)
	}
	for _, remove := range []bool{false, true} {
		if err := PutCompilerOutput(c, id, shared); err != nil {
			t.Fatal(err)
		}
		if remove {
			if err := os.Remove(c.fileName(stdout, "a")); err != nil {
				t.Fatal(err)
			}
		}
		if err := PutCompilerOutput(c, id, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := c.Get(stdout); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("stdout after silence: %v, want missing index", err)
		}
		if got, _, err := GetBytes(c, link); err != nil || !bytes.Equal(got, shared) {
			t.Fatalf("link output = %q, %v; want %q", got, err, shared)
		}
		if got, _, err := GetBytes(c, id); err != nil || len(got) != 0 {
			t.Fatalf("explicit empty entry = %q, %v; want empty hit", got, err)
		}
	}
}

func TestCompilerOutputConcurrent(t *testing.T) {
	c, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	id := dummyID(8)
	stdout := Subkey(id, "stdout")
	if err := PutCompilerOutput(c, id, []byte("previous output")); err != nil {
		t.Fatal(err)
	}
	output := []byte("new output")
	start := make(chan struct{})
	var wg sync.WaitGroup
	for _, data := range [][]byte{output, nil} {
		wg.Go(func() {
			<-start
			if err := PutCompilerOutput(c, id, data); err != nil {
				t.Errorf("concurrent write %q: %v", data, err)
			}
		})
	}
	close(start)
	wg.Wait()
	if _, err := c.Get(stdout); !errors.Is(err, fs.ErrNotExist) {
		got, _, err := GetBytes(c, stdout)
		if err != nil || len(got) != 0 && !bytes.Equal(got, output) {
			t.Fatalf("concurrent result = %q, %v; want silence or %q", got, err, output)
		}
	}
	if err := PutCompilerOutput(c, id, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Get(stdout); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("stdout after final silent build: %v, want missing index", err)
	}
}

const compilerOutputVerifyHelperEnv = "GO_CACHE_COMPILER_OUTPUT_VERIFY_HELPER"

func TestCompilerOutputVerify(t *testing.T) {
	if os.Getenv(compilerOutputVerifyHelperEnv) == "1" {
		testCompilerOutputVerify(t)
		return
	}
	testenv.MustHaveExec(t)
	env := make([]string, 0, len(os.Environ())+2)
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "GODEBUG=") {
			continue
		}
		env = append(env, kv)
	}
	env = append(env, "GODEBUG=gocacheverify=1", compilerOutputVerifyHelperEnv+"=1")
	cmd := exec.Command(os.Args[0], "-test.run", "^TestCompilerOutputVerify$", "-test.v", "-test.count=1")
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("verify helper: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "--- PASS: TestCompilerOutputVerify") {
		t.Fatalf("verify helper did not run TestCompilerOutputVerify:\n%s", out)
	}
}

func testCompilerOutputVerify(t *testing.T) {
	t.Helper()
	initEnv()
	if !verify {
		t.Fatal("GODEBUG=gocacheverify=1 did not enable verify mode")
	}
	c, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := PutCompilerOutput(c, dummyID(1), nil); err != nil {
		t.Fatal(err)
	}
	if e, err := c.get(Subkey(dummyID(1), "stdout")); err != nil || e.Size != 0 {
		t.Fatalf("verified silent entry = %+v, %v; want empty entry", e, err)
	}
	id := dummyID(2)
	if err := PutCompilerOutput(c, id, []byte("previous output")); err != nil {
		t.Fatal(err)
	}
	var panicMsg string
	func() {
		defer func() {
			if r := recover(); r != nil {
				panicMsg = fmt.Sprint(r)
			}
		}()
		if err := PutCompilerOutput(c, id, nil); err != nil {
			panicMsg = err.Error()
		}
	}()
	if !strings.Contains(panicMsg, "cache verify failed") {
		t.Fatalf("panic = %q, want cache verification failure", panicMsg)
	}
}

const compilerOutputVerifyAfterNormalSilentHelperEnv = "GO_CACHE_COMPILER_OUTPUT_VERIFY_AFTER_NORMAL_SILENT_HELPER"
const compilerOutputVerifyAfterNormalSilentDirEnv = "GO_CACHE_COMPILER_OUTPUT_VERIFY_AFTER_NORMAL_SILENT_DIR"

// TestCompilerOutputVerifyAfterNormalSilent exercises cache verification in a
// fresh process after silent compiles were recorded in normal mode against
// the same cache directory.
func TestCompilerOutputVerifyAfterNormalSilent(t *testing.T) {
	if os.Getenv(compilerOutputVerifyAfterNormalSilentHelperEnv) == "1" {
		testCompilerOutputVerifyAfterNormalSilent(t)
		return
	}
	testenv.MustHaveExec(t)
	cacheDir := t.TempDir()
	for _, godebug := range []string{"GODEBUG=gocacheverify=0", "GODEBUG=gocacheverify=1"} {
		env := make([]string, 0, len(os.Environ())+3)
		for _, kv := range os.Environ() {
			if strings.HasPrefix(kv, "GODEBUG=") || strings.HasPrefix(kv, compilerOutputVerifyHelperEnv+"=") || strings.HasPrefix(kv, compilerOutputVerifyAfterNormalSilentHelperEnv+"=") || strings.HasPrefix(kv, compilerOutputVerifyAfterNormalSilentDirEnv+"=") {
				continue
			}
			env = append(env, kv)
		}
		env = append(env, godebug, compilerOutputVerifyAfterNormalSilentHelperEnv+"=1", compilerOutputVerifyAfterNormalSilentDirEnv+"="+cacheDir)
		cmd := exec.Command(os.Args[0], "-test.run", "^TestCompilerOutputVerifyAfterNormalSilent$", "-test.v", "-test.count=1")
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("verify-after-normal-silent helper (%s): %v\n%s", godebug, err, out)
		}
		if !strings.Contains(string(out), "--- PASS: TestCompilerOutputVerifyAfterNormalSilent") {
			t.Fatalf("verify-after-normal-silent helper did not run TestCompilerOutputVerifyAfterNormalSilent (%s):\n%s", godebug, out)
		}
	}
}

func testCompilerOutputVerifyAfterNormalSilent(t *testing.T) {
	t.Helper()
	initEnv()
	cacheDir := os.Getenv(compilerOutputVerifyAfterNormalSilentDirEnv)
	if cacheDir == "" {
		t.Fatal("cache dir env missing")
	}
	c, err := Open(cacheDir)
	if err != nil {
		t.Fatal(err)
	}
	if !verify {
		// Normal mode: record silent compiles for dummyID(21) and
		// dummyID(22). Zero-diagnostic compiles wrap the main archive
		// in SilentArchive so Put/PutOptional record known silence in
		// the main entry and no separate stdout index is written.
		id := dummyID(21)
		if _, _, err := c.Put(id, SilentArchive{ReadSeeker: bytes.NewReader([]byte("object"))}); err != nil {
			t.Fatal(err)
		}
		avail := defaultMinFreeBytes - 1
		configureFreeSpaceForTest(c, defaultMinFreeBytes, 0, defaultLargeWriteBytes, func(string) (uint64, bool) {
			return avail, true
		})
		if _, _, err := c.PutOptional(dummyID(26), SilentArchive{ReadSeeker: bytes.NewReader([]byte("object"))}); !errors.Is(err, ErrSkipped) {
			t.Fatalf("low-space silent archive: %v, want ErrSkipped", err)
		}
		avail = defaultMinFreeBytes + 1<<20
		id = dummyID(22)
		if _, _, err := c.PutOptional(id, SilentArchive{ReadSeeker: bytes.NewReader([]byte("object"))}); err != nil {
			t.Fatal(err)
		}
		// Record diagnostic output for dummyID(24), then evict
		// only its diagnostic index, keeping the main output.
		id = dummyID(24)
		if err := PutCompilerOutput(c, id, []byte("diagnostic")); err != nil {
			t.Fatal(err)
		}
		if err := PutBytes(c, id, []byte("object")); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(c.fileName(Subkey(id, "stdout"), "a")); err != nil {
			t.Fatal(err)
		}
		// Legacy ordinary primary for dummyID(25) with no diagnostic
		// history: no PutCompilerOutput call.
		if err := PutBytes(c, dummyID(25), []byte("object")); err != nil {
			t.Fatal(err)
		}
		return
	}
	capture := func(put func() error) string {
		var panicMsg string
		func() {
			defer func() {
				if r := recover(); r != nil {
					panicMsg = fmt.Sprint(r)
				}
			}()
			if err := put(); err != nil {
				panicMsg = err.Error()
			}
		}()
		return panicMsg
	}
	if panicMsg := capture(func() error {
		return PutCompilerOutput(c, dummyID(26), []byte("diagnostic"))
	}); panicMsg != "" {
		t.Fatalf("diagnostic output after skipped silent archive: panic = %q, want no panic", panicMsg)
	}
	if panicMsg := capture(func() error {
		return PutCompilerOutput(c, dummyID(23), []byte("diagnostic"))
	}); panicMsg != "" {
		t.Fatalf("fresh diagnostic output: panic = %q, want no panic", panicMsg)
	}
	if panicMsg := capture(func() error {
		return PutCompilerOutput(c, dummyID(24), []byte("diagnostic"))
	}); panicMsg != "" {
		t.Fatalf("diagnostic output after evicted diagnostic index: panic = %q, want no panic", panicMsg)
	}
	if panicMsg := capture(func() error {
		return PutCompilerOutput(c, dummyID(25), []byte("diagnostic"))
	}); panicMsg != "" {
		t.Fatalf("diagnostic output after legacy ordinary primary with no diagnostic history: panic = %q, want no panic", panicMsg)
	}
	if panicMsg := capture(func() error {
		return PutCompilerOutput(c, dummyID(22), []byte("diagnostic"))
	}); !strings.Contains(panicMsg, "cache verify failed") {
		t.Fatalf("diagnostic output after PutOptional-written silent entry: panic = %q, want cache verification failure", panicMsg)
	}
	if panicMsg := capture(func() error {
		return PutCompilerOutput(c, dummyID(22), nil)
	}); panicMsg != "" {
		t.Fatalf("silent output after normal silent compile: panic = %q, want no panic", panicMsg)
	}
	if panicMsg := capture(func() error {
		return PutCompilerOutput(c, dummyID(21), []byte("diagnostic"))
	}); !strings.Contains(panicMsg, "cache verify failed") {
		t.Fatalf("diagnostic output after normal silent compile: panic = %q, want cache verification failure", panicMsg)
	}
}

func BenchmarkCompilerOutputLookup(b *testing.B) {
	for _, name := range []string{"stored-empty", "omitted"} {
		b.Run(name, func(b *testing.B) {
			c, err := Open(b.TempDir())
			if err != nil {
				b.Fatal(err)
			}
			const actions = 64
			for i := range actions {
				if name == "stored-empty" {
					err = PutBytes(c, Subkey(dummyID(i), "stdout"), nil)
				} else {
					err = PutCompilerOutput(c, dummyID(i), nil)
				}
				if err != nil {
					b.Fatal(err)
				}
			}
			var files, blocks int64
			err = filepath.WalkDir(c.dir, func(path string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return err
				}
				files++
				if runtime.GOOS == "linux" {
					info, err := d.Info()
					if err != nil {
						return err
					}
					blocks += reflect.ValueOf(info.Sys()).Elem().FieldByName("Blocks").Int()
				}
				return nil
			})
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			i := 0
			for b.Loop() {
				GetBytes(c, Subkey(dummyID(i%actions), "stdout"))
				i++
			}
			b.ReportMetric(float64(files)/actions, "files/action")
			if runtime.GOOS == "linux" {
				b.ReportMetric(float64(blocks)/actions, "512B-blocks/action")
			}
		})
	}
}
