// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package work

import (
	"fmt"
	"internal/testenv"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"cmd/go/internal/cache"
)

func TestMain(m *testing.M) {
	if driver := os.Getenv("GO_TEST_GCCID_DRIVER"); driver != os.Args[0] && driver != "1" {
		os.Exit(m.Run())
	}
	if err := runGccIDDriver(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
}

func runGccIDDriver() error {
	args := os.Args[1:]
	if i := slices.Index(args, "-###"); i < 0 || !slices.Equal(args[i:], []string{"-###", "-x", "c", "-c", "-"}) {
		if os.Getenv("GO_TEST_FLAG_DRIVER") == "1" {
			return runFlagDriver(args)
		}
		return fmt.Errorf("unexpected compiler arguments: %q", args)
	}
	f, err := os.OpenFile("probes", os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return fmt.Errorf("open probe count: %w", err)
	}
	if _, err := f.WriteString("x"); err != nil {
		f.Close()
		return fmt.Errorf("record probe: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close probe count: %w", err)
	}
	version := "gcc version 1.2.3"
	if exe, err := os.Executable(); err != nil {
		return fmt.Errorf("executable: %w", err)
	} else if data, err := os.ReadFile(filepath.Join(filepath.Dir(exe), "version")); err == nil {
		if v := strings.TrimSpace(string(data)); v != "" {
			version = v
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("read version: %w", err)
	}
	if compiler := os.Getenv("GO_TEST_GCCID_UNDERLYING"); compiler != "" {
		fmt.Println(version + " experimental")
		fmt.Printf(" %q -quiet -\n", compiler)
	} else {
		fmt.Println(version)
	}
	return nil
}

func copyTestExecutable(t *testing.T, dst string) {
	t.Helper()
	src, err := os.Open(testenv.Executable(t))
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0700)
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.Copy(out, src)
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		t.Fatal(err)
	}
}

func TestGccCompilerIDDiskReuse(t *testing.T) {
	if dir := os.Getenv("GO_TEST_GCCID_CHILD"); dir == "" || dir != os.Getenv("GOCACHE") {
		privateCache := t.TempDir()
		cmd := testenv.Command(t, testenv.Executable(t), "-test.run=^TestGccCompilerIDDiskReuse$")
		cmd.Env = append(cmd.Environ(), "GO_TEST_GCCID_CHILD="+privateCache, "GODEBUG=", "GOENV=off",
			"GOCACHE="+privateCache, "GOCACHEPROG=", "GOROOT="+testenv.GOROOT(t),
			"GORACE="+os.Getenv("GORACE")+" atexit_sleep_ms=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("gccCompilerID subprocess: %v\n%s", err, out)
		}
		return
	}
	t.Run("driver", func(t *testing.T) { testGccCompilerID(t, "") })
	t.Run("driver-and-compiler", func(t *testing.T) { testGccCompilerID(t, "./compiler proper") })
	t.Run("wrapped-driver", testGccCompilerIDWrapped)
}

func testGccCompilerIDWrapped(t *testing.T) {
	envPath, err := exec.LookPath("env")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	t.Chdir(root)
	t.Setenv("GO_TEST_GCCID_DRIVER", "1")
	t.Setenv("GO_TEST_GCCID_UNDERLYING", "")
	copyExe := func(dst string) { copyTestExecutable(t, dst) }
	cases := []struct {
		dir     string
		version string
	}{
		{"one", "gcc version 1.2.3"},
		{"two", "gcc version 4.5.6"},
	}
	for _, tc := range cases {
		dir := filepath.Join(root, tc.dir)
		if err := os.Mkdir(dir, 0755); err != nil {
			t.Fatal(err)
		}
		copyExe(filepath.Join(dir, "gcc"))
		if err := os.WriteFile(filepath.Join(dir, "version"), []byte(tc.version), 0644); err != nil {
			t.Fatal(err)
		}
	}
	var probes int64
	var firstID cache.ActionID
	for i, tc := range cases {
		t.Setenv("PATH", filepath.Join(root, tc.dir))
		b := NewBuilder(root, nil)
		t.Cleanup(func() { b.Close() })
		id, ok := b.gccCompilerIDArgs([]string{envPath, "gcc"})
		if !ok {
			t.Fatalf("PATH %s: gccCompilerIDArgs returned ok=false", tc.dir)
		}
		info, err := os.Stat("probes")
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Size() - probes; got != 1 {
			t.Fatalf("PATH %s: %d new probes, want 1", tc.dir, got)
		}
		probes = info.Size()
		if i == 0 {
			firstID = id
		} else if id == firstID {
			t.Fatalf("PATH %s: gccCompilerIDArgs returned %x, want distinct from first ID %x", tc.dir, id, firstID)
		}
	}
}

func TestGccCompilerIDWrappedPath(t *testing.T) {
	f := newGccIDFixture(t, "")
	t.Setenv("GO_TEST_FLAG_DRIVER", "1")
	t.Setenv("CGO_CFLAGS", "-DACCEPT")
	dirA := t.TempDir()
	dirB := t.TempDir()
	script := fmt.Sprintf("#!/bin/sh\nexec %q \"$@\"\n", f.driver)
	for _, dir := range []string{dirA, dirB} {
		if err := os.WriteFile(filepath.Join(dir, "fakecc"), []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	envPath, err := exec.LookPath("env")
	if err != nil {
		t.Fatal(err)
	}
	originalPATH := os.Getenv("PATH")
	compiler := []string{envPath, "fakecc", "--prefix=two words", "--target=A"}
	checkProbes := func(step string, want int64) {
		t.Helper()
		for _, name := range []string{"probes", "flag-probes"} {
			info, err := os.Stat(name)
			if err != nil {
				t.Fatal(err)
			}
			if info.Size() != want {
				t.Fatalf("%s: %s has %d bytes, want %d", step, name, info.Size(), want)
			}
		}
	}
	t.Setenv("PATH", dirA+string(os.PathListSeparator)+originalPATH)
	first := f.builder()
	first.checkFlag(t, compiler, "-fdecision", true)
	checkProbes("first", 1)
	second := f.builder()
	second.checkFlag(t, compiler, "-fdecision", true)
	checkProbes("second", 1)
	t.Setenv("PATH", dirB+string(os.PathListSeparator)+originalPATH)
	third := first
	third.checkFlag(t, compiler, "-fdecision", true)
	checkProbes("switched PATH", 2)
}

func TestGccCompilerIDWrappedPathAssignment(t *testing.T) {
	f := newGccIDFixture(t, "")
	t.Setenv("GO_TEST_FLAG_DRIVER", "1")
	t.Setenv("CGO_CFLAGS", "-DACCEPT")
	toolDir := t.TempDir()
	outerDir := t.TempDir()
	script := fmt.Sprintf("#!/bin/sh\nexec %q \"$@\"\n", f.driver)
	for _, dir := range []string{toolDir, outerDir} {
		if err := os.WriteFile(filepath.Join(dir, "fakecc"), []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	envPath, err := exec.LookPath("env")
	if err != nil {
		t.Fatal(err)
	}
	originalPATH := os.Getenv("PATH")
	t.Setenv("PATH", outerDir+string(os.PathListSeparator)+originalPATH)
	compiler := []string{envPath, "PATH=" + toolDir, "fakecc", "--prefix=two words", "--target=A"}
	checkProbes := func(step string, want int64) {
		t.Helper()
		for _, name := range []string{"probes", "flag-probes"} {
			info, err := os.Stat(name)
			if err != nil {
				t.Fatal(err)
			}
			if info.Size() != want {
				t.Fatalf("%s: %s has %d bytes, want %d", step, name, info.Size(), want)
			}
		}
	}
	first := f.builder()
	first.checkFlag(t, compiler, "-fdecision", true)
	checkProbes("first", 1)
	second := f.builder()
	second.checkFlag(t, compiler, "-fdecision", true)
	checkProbes("second", 2)
	longerScript := script + "# changed wrapper\n"
	if err := os.WriteFile(filepath.Join(toolDir, "fakecc"), []byte(longerScript), 0700); err != nil {
		t.Fatal(err)
	}
	third := first
	third.checkFlag(t, compiler, "-fdecision", true)
	checkProbes("changed toolDir fakecc", 3)
}

func TestGccCompilerIDCacheLauncherReprobes(t *testing.T) {
	envPath, err := exec.LookPath("env")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		args func(ccache string) []string
	}{
		{"direct", func(ccache string) []string { return []string{ccache, "target"} }},
		{"env", func(ccache string) []string { return []string{envPath, ccache, "target"} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			t.Chdir(root)
			t.Setenv("GO_TEST_GCCID_DRIVER", "1")
			t.Setenv("GO_TEST_GCCID_UNDERLYING", "")
			for _, v := range []struct {
				dir     string
				version string
			}{
				{"one", "gcc version 1.2.3"},
				{"two", "gcc version 4.5.6"},
			} {
				dir := filepath.Join(root, v.dir)
				if err := os.Mkdir(dir, 0755); err != nil {
					t.Fatal(err)
				}
				copyTestExecutable(t, filepath.Join(dir, "target"))
				if err := os.WriteFile(filepath.Join(dir, "version"), []byte(v.version), 0644); err != nil {
					t.Fatal(err)
				}
			}
			ccache := filepath.Join(root, "ccache")
			script := "#!/bin/sh\ncompiler=$CCACHE_PATH/$1\nshift\nexec \"$compiler\" \"$@\"\n"
			if err := os.WriteFile(ccache, []byte(script), 0755); err != nil {
				t.Fatal(err)
			}
			compiler := tc.args(ccache)
			ccacheBuilder := NewBuilder(root, nil)
			t.Cleanup(func() { ccacheBuilder.Close() })
			lookup := func(step, compilerDir string, wantTotal int64) cache.ActionID {
				t.Helper()
				t.Setenv("CCACHE_PATH", compilerDir)
				id, ok := ccacheBuilder.gccCompilerIDArgs(compiler)
				if !ok {
					t.Fatalf("%s: gccCompilerIDArgs returned ok=false", step)
				}
				info, err := os.Stat("probes")
				if err != nil {
					t.Fatal(err)
				}
				if got := info.Size(); got != wantTotal {
					t.Fatalf("%s: %d total probes, want %d", step, got, wantTotal)
				}
				return id
			}
			one := filepath.Join(root, "one")
			two := filepath.Join(root, "two")
			first := lookup("first ccache compiler", one, 1)
			lookup("same ccache compiler again", one, 2)
			second := lookup("changed CCACHE_PATH", two, 3)
			if second == first {
				t.Fatalf("changed CCACHE_PATH returned first compiler ID %x", second)
			}
		})
	}
}

func TestGccCompilerIDWrappedNonEnvReprobes(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	t.Setenv("GO_TEST_GCCID_DRIVER", "1")
	t.Setenv("GO_TEST_GCCID_UNDERLYING", "")
	for _, tc := range []struct {
		dir     string
		version string
	}{
		{"one", "gcc version 1.2.3"},
		{"two", "gcc version 4.5.6"},
	} {
		dir := filepath.Join(root, tc.dir)
		if err := os.Mkdir(dir, 0755); err != nil {
			t.Fatal(err)
		}
		copyTestExecutable(t, filepath.Join(dir, "gcc"))
		if err := os.WriteFile(filepath.Join(dir, "version"), []byte(tc.version), 0644); err != nil {
			t.Fatal(err)
		}
	}
	wrapper := filepath.Join(root, "nice")
	script := "#!/bin/sh\ncompiler=$CCACHE_PATH/$1\nshift\nexec \"$compiler\" \"$@\"\n"
	if err := os.WriteFile(wrapper, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	wrapperBuilder := NewBuilder(root, nil)
	t.Cleanup(func() { wrapperBuilder.Close() })
	lookup := func(step, compilerDir string, wantTotal int64) cache.ActionID {
		t.Helper()
		t.Setenv("CCACHE_PATH", compilerDir)
		id, ok := wrapperBuilder.gccCompilerIDArgs([]string{wrapper, "gcc"})
		if !ok {
			t.Fatalf("%s: gccCompilerIDArgs returned ok=false", step)
		}
		info, err := os.Stat("probes")
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Size(); got != wantTotal {
			t.Fatalf("%s: %d total probes, want %d", step, got, wantTotal)
		}
		return id
	}
	one := filepath.Join(root, "one")
	two := filepath.Join(root, "two")
	lookup("first wrapped compiler", one, 1)
	second := lookup("same wrapped compiler again", one, 2)
	third := lookup("changed CCACHE_PATH", two, 3)
	if third == second {
		t.Fatalf("changed CCACHE_PATH returned second compiler ID %x", third)
	}
}

type gccIDFixture struct {
	t        *testing.T
	driver   string
	compiler string
	probes   int64
}

func newGccIDFixture(t *testing.T, compiler string) *gccIDFixture {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)
	driver := filepath.Join(dir, "gcc driver.exe")
	src, err := os.Open(testenv.Executable(t))
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	dst, err := os.OpenFile(driver, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0700)
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.Copy(dst, src)
	if closeErr := dst.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GO_TEST_GCCID_DRIVER", driver)
	t.Setenv("GO_TEST_GCCID_UNDERLYING", compiler)
	if compiler != "" {
		if err := os.WriteFile(compiler, []byte("\xff Go build ID: \"original\"\n \xff"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	return &gccIDFixture{t: t, driver: driver, compiler: compiler}
}

func (f *gccIDFixture) builder() *Builder {
	b := NewBuilder(filepath.Dir(f.driver), nil)
	f.t.Cleanup(func() { b.Close() })
	return b
}

func (f *gccIDFixture) lookup(step string, b *Builder, additional int64, wantOK bool) cache.ActionID {
	return f.lookupArgs(step, b, []string{f.driver}, additional, wantOK)
}

func (f *gccIDFixture) lookupArgs(step string, b *Builder, args []string, additional int64, wantOK bool) cache.ActionID {
	f.t.Helper()
	id, ok := b.gccCompilerIDArgs(args)
	if ok != wantOK {
		f.t.Fatalf("%s: gccCompilerID returned ok=%v, want %v", step, ok, wantOK)
	}
	info, err := os.Stat("probes")
	if err != nil {
		f.t.Fatal(err)
	}
	if got := info.Size() - f.probes; got != additional {
		f.t.Fatalf("%s: %d new probes, want %d", step, got, additional)
	}
	f.probes = info.Size()
	return id
}

func testGccCompilerID(t *testing.T, compiler string) {
	f := newGccIDFixture(t, compiler)
	first, second := f.builder(), f.builder()
	id := f.lookup("cold", first, 1, true)
	if got := f.lookup("warm", second, 0, true); got != id {
		t.Fatalf("disk hit returned %x, want %x", got, id)
	}

	step1ID := f.lookupArgs("step 1 cold", second, []string{f.driver, "-DSTEP=1"}, 1, true)
	if got := f.lookupArgs("step 1 warm", first, []string{f.driver, "-DSTEP=1"}, 0, true); got != step1ID {
		t.Fatalf("step 1 disk hit returned %x, want %x", got, step1ID)
	}
	step2ID := f.lookupArgs("step 2 cold", first, []string{f.driver, "-DSTEP=2"}, 1, true)
	if step1ID == id {
		t.Fatalf("step 1 returned base ID %x", step1ID)
	}
	if step2ID == id || step2ID == step1ID {
		t.Fatalf("step 2 returned %x, want distinct from base %x and step 1 %x", step2ID, id, step1ID)
	}

	h := cache.NewHash("gccCompilerID")
	fmt.Fprintf(h, "gccCompilerID %q %q", f.driver, strings.Join(logosFlagKeyArgs([]string{f.driver}, first.WorkDir), "\x00"))
	key := h.Sum()
	put := func(record string) {
		t.Helper()
		if err := cache.PutBytes(cache.Default(), key, []byte(record)); err != nil {
			t.Fatal(err)
		}
	}
	pair := func(path string) string {
		t.Helper()
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		return path + "\x00" + statString(info) + "\x00"
	}
	driverPair := pair(f.driver)
	var compilerPair string
	if compiler != "" {
		compilerPair = pair(compiler)
	}
	prefix := driverPair + compilerPair
	other := cache.ActionID{1: 42}
	tail := string(other[:])
	put(prefix + tail)
	for _, b := range []*Builder{first, second} {
		if got := f.lookup("memoized", b, 0, true); got != id {
			t.Fatalf("memoized lookup returned %x, want %x", got, id)
		}
	}
	if got := f.lookup("binary ID", f.builder(), 0, true); got != other {
		t.Fatalf("binary ID returned %x, want %x", got, other)
	}

	badRecord := func(name, record string) {
		t.Helper()
		put(record)
		if got := f.lookup(name, f.builder(), 1, true); got != id {
			t.Fatalf("%s: fresh probe returned %x, want %x", name, got, id)
		}
	}
	badRecord("no pairs", tail)
	badRecord("bad driver stat", f.driver+"\x00bad\x00"+compilerPair+tail)
	badRecord("missing path separator", strings.Replace(prefix, "\x00", "", 1)+tail)
	badRecord("missing terminator", prefix[:len(prefix)-1]+tail)
	badRecord("damaged terminator", prefix[:len(prefix)-1]+"!"+tail)
	badRecord("extra field", prefix+"orphan\x00"+tail)
	badRecord("repeated driver", prefix+driverPair+tail)
	badRecord("short ID", prefix+tail[:len(tail)-1])
	if compiler != "" {
		badRecord("wrong driver", compilerPair+tail)
		badRecord("bad compiler stat", driverPair+compiler+"\x00bad\x00"+tail)
	}
	f.checkExecutableChanges()
}

func (f *gccIDFixture) checkExecutableChanges() {
	past := time.Unix(946684800, 0)
	if err := os.Chtimes(f.driver, past, past); err != nil {
		f.t.Fatal(err)
	}
	id := f.lookup("changed driver", f.builder(), 1, true)
	if f.compiler != "" {
		if err := os.WriteFile(f.compiler, []byte("\xff Go build ID: \"replacement\"\n \xff"), 0700); err != nil {
			f.t.Fatal(err)
		}
		if got := f.lookup("changed compiler", f.builder(), 1, true); got == id {
			f.t.Fatal("new compiler build ID did not change the compiler identity")
		}
		if err := os.Remove(f.compiler); err != nil {
			f.t.Fatal(err)
		}
		f.lookup("missing compiler", f.builder(), 1, false)
	}
	if err := os.Remove(f.driver); err != nil {
		f.t.Fatal(err)
	}
	f.lookup("missing driver", f.builder(), 0, false)
}
