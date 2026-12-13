// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ssa

import (
	"bytes"
	"fmt"
	"internal/cpu"
	"internal/testenv"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func TestLogosAutovecPageProgress(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs scalar and vector programs")
	}
	switch runtime.GOARCH {
	case "amd64":
		x := &cpu.X86
		if !(x.HasSSE3 && x.HasSSSE3 && x.HasCX16 && x.HasSSE41 && x.HasSSE42 && x.HasPOPCNT && x.HasLAHF &&
			x.HasAVX && x.HasAVX2 && x.HasFMA && x.HasMOVBE && x.HasOSXSAVE && x.HasF16C && x.HasLZCNT && x.HasBMI1 && x.HasBMI2) {
			t.Skip("CPU or OS does not support GOAMD64=v3")
		}
	case "arm64":
	default:
		t.Skip("no autovec execution target")
	}
	testenv.MustHaveGoBuild(t)
	testenv.MustHaveExec(t)

	dir := t.TempDir()
	sourcePath := filepath.Join(dir, "main.go")
	var source strings.Builder
	source.WriteString(autovecPageChild)
	widths := [...]int{1, 2, 4, 8}
	var storeLines [len(widths)]int
	for k, size := range widths {
		kernel := fmt.Sprintf(autovecPageKernel, size*8, size*8)
		beforeStore, _, _ := strings.Cut(kernel, "dst[i] = ")
		storeLines[k] = strings.Count(source.String(), "\n") + strings.Count(beforeStore, "\n") + 1
		source.WriteString(kernel)
	}
	if err := os.WriteFile(sourcePath, []byte(source.String()), 0600); err != nil {
		t.Fatal(err)
	}
	const diagnostics = "-d=ssa/check/on,ssa/autovec/debug=1"
	var executables []string
	for _, build := range []struct {
		name, amd64, experiment, flags string
		reports                        int
	}{
		{"scalar", "v3", "simd", diagnostics + ",ssa/autovec/off", 0},
		{"vector", "v3", "simd", diagnostics, 1},
		{"vector-v4", "v4", "simd", diagnostics, 1},
		{"nosimd", "v3", "nosimd", diagnostics, 0},
		{"no-optimization", "v3", "simd", "-N " + diagnostics, 0},
	} {
		if build.amd64 == "v4" && runtime.GOARCH != "amd64" {
			continue
		}
		exe := filepath.Join(dir, build.name)
		cmd := testenv.CleanCmdEnv(testenv.Command(t, testenv.GoToolPath(t), "build", "-p=2", "-gcflags="+build.flags, "-o", exe, sourcePath))
		cmd.Env = append(cmd.Env, "GOFLAGS=", "GOENV=off", "GOWORK=off", "CGO_ENABLED=0", "GOTOOLCHAIN=local",
			"GOCOMPILEDEBUG=", "GOOS=linux", "GOARCH="+runtime.GOARCH, "GOAMD64="+build.amd64, "GOARM64=v8.0", "GOEXPERIMENT="+build.experiment)
		report, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s build: %v\n%s", build.name, err, report)
		}
		for k, size := range widths {
			message := fmt.Sprintf("autovectorized %d-bit integer loop with %d lanes", size*8, 16/size)
			if n := bytes.Count(report, []byte(message)); n != build.reports {
				t.Fatalf("%s build: found %d reports for %q, want %d\n%s", build.name, n, message, build.reports, report)
			}
			if build.reports == 0 {
				continue
			}
			target := regexp.MustCompile(fmt.Sprintf(`(?m)(?:^|/)main\.go:%d:[0-9]+: %s$`, storeLines[k], regexp.QuoteMeta(message)))
			if !target.Match(report) {
				t.Fatalf("%s build: %q is not reported at the mapPage%d store on line %d\n%s", build.name, message, size*8, storeLines[k], report)
			}
		}
		if build.amd64 == "v4" && !cpu.X86.HasAVX512 {
			t.Run(build.name, func(t *testing.T) { t.Skip("CPU or OS does not support GOAMD64=v4") })
			continue
		}
		executables = append(executables, exe)
	}

	page := os.Getpagesize()
	image := make([]byte, 10*page)
	for i := range image {
		image[i] = byte((i*29 + i/17) & 127)
	}
	for _, size := range widths {
		lanes := 16 / size
		aligned := [3]int{2 * page, 5 * page, 8 * page}
		staggered := [3]int{aligned[0] - 3*size + 1, aligned[1] - 5*size + 3, aligned[2] - 7*size + 5}
		t.Run(fmt.Sprintf("uint%d", size*8), func(t *testing.T) {
			run := func(name string, tc autovecPageCase) {
				t.Run(name, func(t *testing.T) { tc.check(t, executables, size, page, image) })
			}
			lengths := make(map[string]*autovecPageBatch, len(executables))
			for n := range autovecPageLengths {
				run(fmt.Sprintf("length-%d", n), autovecPageCase{bases: staggered, length: n, lengths: lengths})
			}
			for _, n := range []int{0, 1, lanes - 1, lanes, lanes + 1, 2*lanes + 1} {
				run(fmt.Sprintf("start-3/range-%d", n), autovecPageCase{bases: staggered, start: 3, length: 3 + n})
			}
			run("negative-start", autovecPageCase{bases: staggered, start: -1, length: 33})
			run("bounds-panic-after-17", autovecPageCase{bases: staggered, start: 3, length: 36, shortB: 20})
			run("inactive", autovecPageCase{bases: aligned, start: 4, length: 3})
			run("aligned", autovecPageCase{bases: aligned, length: page / size})
			run("aligned-1024", autovecPageCase{bases: aligned, length: 1024})
			run("resume-after-crossings", autovecPageCase{bases: staggered, start: 1, length: page/size + 9})
			for _, shift := range []int{-1, 0, 1} {
				bases := staggered
				bases[1] = bases[0] + shift*size
				run(fmt.Sprintf("overlap-%+d", shift), autovecPageCase{bases: bases, start: 1, length: page/size + 9})
			}
			for stream, role := range []string{"store", "first-load", "second-load"} {
				for _, done := range []int{0, lanes - 1, lanes, lanes + 1, page/size + lanes - 1} {
					start := 3
					if done == lanes-1 {
						start = 0
					}
					tc := autovecPageCase{bases: staggered, start: start, length: start + done + lanes + 1}
					tc.bases[stream] = aligned[stream] - (start+done)*size
					if stream == 0 {
						tc.readOnly = 1 << (aligned[stream] / page)
					} else {
						tc.inaccessible = 1 << (aligned[stream] / page)
					}
					run(fmt.Sprintf("%s/%d-before-fault", role, done), tc)
				}
			}
			run("first-load-inside-page", autovecPageCase{bases: aligned, start: 1, length: 2*lanes + 1, inaccessible: 1 << 5})
			storeInside := autovecPageCase{bases: aligned, start: 1, length: 2*lanes + 1, readOnly: 1 << 2}
			run("store-inside-page", storeInside)
			storeInside.recoverFault = true
			run("recover-store-inside-page", storeInside)
			bases := aligned
			bases[0] -= 2 * lanes * size
			bases[2] -= (2*lanes - 1) * size
			firstLoad := autovecPageCase{bases: bases, length: 3 * lanes, readOnly: 1 << 2, inaccessible: 1 << 8}
			run("first-fault-is-load", firstLoad)
			firstLoad.recoverFault = true
			run("recover-first-load", firstLoad)
			bases[0] += 2 * size
			run("first-fault-is-store", autovecPageCase{bases: bases, length: 3 * lanes, readOnly: 1 << 2, inaccessible: 1 << 8})
			bases[1] = bases[0]
			run("fault-with-identical-slices", autovecPageCase{bases: bases, length: 3 * lanes, readOnly: 1 << 2})
		})
	}
}

const autovecPageLengths = 34

type autovecPageBatch struct {
	indices [autovecPageLengths]int
	image   []byte
}

type autovecPageCase struct {
	bases                  [3]int
	start, length, shortB  int
	readOnly, inaccessible int
	recoverFault           bool
	lengths                map[string]*autovecPageBatch
}

var autovecPageFault = regexp.MustCompile(`(?m)^unexpected fault address (0x[0-9a-f]+)$`)

func runAutovecPageLengths(t *testing.T, exe string, args []string, initial []byte) *autovecPageBatch {
	t.Helper()
	if err := os.WriteFile(args[0], bytes.Repeat(initial, autovecPageLengths), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := testenv.CleanCmdEnv(testenv.Command(t, exe, append(args, strconv.Itoa(autovecPageLengths))...))
	cmd.Env = append(cmd.Env, "GOTRACEBACK=single")
	out, err := cmd.CombinedOutput()
	reader := bytes.NewReader(out)
	var base uint64
	if _, scanErr := fmt.Fscanf(reader, "base=%x\n", &base); err != nil || scanErr != nil {
		t.Logf("%s did not complete all lengths: %v\n%s", filepath.Base(exe), err, out)
		return nil
	}
	batch := new(autovecPageBatch)
	for n := range batch.indices {
		if _, err := fmt.Fscanf(reader, "index=%d\n", &batch.indices[n]); err != nil {
			t.Logf("%s missing loop index for length %d:\n%s", filepath.Base(exe), n, out)
			return nil
		}
	}
	if reader.Len() != 0 {
		t.Fatalf("%s unexpected output:\n%s", filepath.Base(exe), out)
	}
	batch.image, err = os.ReadFile(args[0])
	if err != nil {
		t.Logf("%s missing batch witness: %v", filepath.Base(exe), err)
		return nil
	}
	if want := len(initial) * autovecPageLengths; len(batch.image) != want {
		if len(batch.image) < want {
			t.Logf("%s truncated witness length %d, want %d", filepath.Base(exe), len(batch.image), want)
			return nil
		}
		t.Fatalf("%s witness length %d, want %d", filepath.Base(exe), len(batch.image), want)
	}
	return batch
}

func checkAutovecPageWitness(t *testing.T, exe string, got, want []byte) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s witness length %d, want %d", filepath.Base(exe), len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%s byte %d = %#02x, scalar progress requires %#02x", filepath.Base(exe), i, got[i], want[i])
		}
	}
}

func (tc autovecPageCase) check(t *testing.T, executables []string, size, page int, initial []byte) {
	t.Helper()
	want := bytes.Clone(initial)
	faultPage, faultElement := -1, 0
	bLength := tc.length
	if tc.shortB != 0 {
		bLength = tc.shortB
	}
	final := tc.start
	for ; final >= 0 && final < bLength; final++ {
		dst, a, b := tc.bases[0]+final*size, tc.bases[1]+final*size, tc.bases[2]+final*size
		for _, addr := range []int{a, b} {
			if pageIndex := (addr + size - 1) / page; tc.inaccessible&(1<<pageIndex) != 0 {
				faultPage, faultElement = pageIndex, addr
				break
			}
		}
		if faultPage >= 0 {
			break
		}
		if pageIndex := (dst + size - 1) / page; (tc.readOnly|tc.inaccessible)&(1<<pageIndex) != 0 {
			faultPage, faultElement = pageIndex, dst
			break
		}
		carry := 37
		for j := range size {
			carry += int(want[a+j]) + int(want[b+j])
			want[dst+j] = byte(carry)
			carry >>= 8
		}
	}
	path := filepath.Join(t.TempDir(), "witness")
	args := []string{path}
	for _, n := range []int{size, tc.start, tc.length, tc.bases[0], tc.bases[1], tc.bases[2], tc.readOnly, tc.inaccessible, bLength} {
		args = append(args, strconv.Itoa(n))
	}
	args = append(args, strconv.FormatBool(tc.recoverFault))
	run := func(t *testing.T, exe string) (panicValue string, faultOffset uint64) {
		t.Helper()
		if tc.lengths != nil {
			batch, tried := tc.lengths[exe]
			if !tried {
				batch = runAutovecPageLengths(t, exe, args, initial)
				tc.lengths[exe] = batch
			}
			if batch != nil {
				if index := batch.indices[tc.length]; index != final {
					t.Fatalf("%s final index = %d, scalar progress requires %d", filepath.Base(exe), index, final)
				}
				offset := tc.length * len(initial)
				checkAutovecPageWitness(t, exe, batch.image[offset:offset+len(initial)], want)
				return "", 0
			}
		}
		if err := os.WriteFile(path, initial, 0600); err != nil {
			t.Fatal(err)
		}
		cmd := testenv.CleanCmdEnv(testenv.Command(t, exe, args...))
		cmd.Env = append(cmd.Env, "GOTRACEBACK=single")
		out, err := cmd.CombinedOutput()
		var base, address uint64
		reader := bytes.NewReader(out)
		if _, scanErr := fmt.Fscanf(reader, "base=%x\n", &base); scanErr != nil {
			t.Fatalf("%s did not reach the kernel: %v\n%s", filepath.Base(exe), err, out)
		}
		switch {
		case tc.recoverFault:
			if err != nil {
				t.Fatalf("%s did not recover: %v\n%s", filepath.Base(exe), err, out)
			}
			if _, scanErr := fmt.Fscanf(reader, "recovered=%x\n", &address); scanErr != nil {
				t.Fatalf("%s did not report a recovered fault:\n%s", filepath.Base(exe), out)
			}
		case faultPage >= 0:
			match := autovecPageFault.FindSubmatch(out)
			frame := fmt.Sprintf("main.mapPage%d(", size*8)
			if err == nil || cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 2 || match == nil || !bytes.Contains(out, []byte(frame)) {
				t.Fatalf("%s did not fault in %s: %v\n%s", filepath.Base(exe), frame, err, out)
			}
			var parseErr error
			address, parseErr = strconv.ParseUint(string(match[1]), 0, 64)
			if parseErr != nil {
				t.Fatal(parseErr)
			}
		default:
			var index int
			if _, scanErr := fmt.Fscanf(reader, "index=%d\n", &index); err != nil || scanErr != nil {
				t.Fatalf("%s did not report the loop index: %v\n%s", filepath.Base(exe), err, out)
			}
			if index != final {
				t.Fatalf("%s final index = %d, scalar progress requires %d", filepath.Base(exe), index, final)
			}
			panicValue = string(out[len(out)-reader.Len():])
			if final < tc.length {
				if !strings.HasPrefix(panicValue, "panic=") || !strings.Contains(panicValue, fmt.Sprintf("index out of range [%d]", final)) {
					t.Fatalf("%s did not report a bounds panic at index %d:\n%s", filepath.Base(exe), final, out)
				}
			} else if panicValue != "" {
				t.Fatalf("%s unexpected output:\n%s", filepath.Base(exe), out)
			}
		}
		if faultPage >= 0 {
			faultOffset = address - base
			if address < base || faultOffset/uint64(page) != uint64(faultPage) ||
				faultOffset < uint64(faultElement) || faultOffset >= uint64(faultElement+size) {
				t.Fatalf("%s fault address %#x (mapping %#x), scalar progress requires page %d inside element %d at offset %#x\n%s",
					filepath.Base(exe), address, base, faultPage, final, faultElement, out)
			}
		}
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		checkAutovecPageWitness(t, exe, got, want)

		return panicValue, faultOffset
	}
	wantPanic, wantOffset := run(t, executables[0])
	for _, exe := range executables[1:] {
		t.Run(filepath.Base(exe), func(t *testing.T) {
			gotPanic, gotOffset := run(t, exe)
			if gotPanic != wantPanic {
				t.Fatalf("panic = %q, scalar panic = %q", gotPanic, wantPanic)
			}
			if gotOffset != wantOffset {
				t.Fatalf("fault offset = %#x, scalar fault offset = %#x", gotOffset, wantOffset)
			}
		})
	}
}

const autovecPageKernel = `
//go:noinline
func mapPage%d(dst, a, b []uint%d, start int) int {
	if start > len(dst) || len(dst) > len(a) {
		return start
	}
	if start < 0 || len(dst) > len(b) {
		return mapChecked(dst, a, b, start)
	}
	i := start
	for ; i < len(dst); i++ {
		dst[i] = a[i] + b[i] + 37
	}
	return i
}
`

const autovecPageChild = `package main

import (
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"strconv"
	"syscall"
	"unsafe"
)

func view[T uint8 | uint16 | uint32 | uint64](mem []byte, offset, length int) []T {
	return unsafe.Slice((*T)(unsafe.Pointer(&mem[offset])), length)
}

func mapChecked[T uint8 | uint16 | uint32 | uint64](dst, a, b []T, i int) int {
	defer func() { fmt.Printf("index=%d\n", i) }()
	for ; i < len(dst); i++ {
		dst[i] = a[i] + b[i] + 37
	}
	return i
}

func main() {
	var n [9]int
	for i := range n {
		var err error
		n[i], err = strconv.Atoi(os.Args[i+2])
		if err != nil {
			panic(err)
		}
	}
	size, start, length, d, a, b, readOnly, inaccessible, bLength := n[0], n[1], n[2], n[3], n[4], n[5], n[6], n[7], n[8]
	page := os.Getpagesize()
	count := 1
	if len(os.Args) > 12 {
		length, bLength = 0, 0
		var err error
		count, err = strconv.Atoi(os.Args[12])
		if err != nil {
			panic(err)
		}
	}
	file, err := os.OpenFile(os.Args[1], os.O_RDWR, 0)
	if err != nil {
		panic(err)
	}
	mem, err := syscall.Mmap(int(file.Fd()), 0, count*10*page, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
	if err != nil {
		panic(err)
	}
	if err := file.Close(); err != nil {
		panic(err)
	}
	for i := 0; i < 10; i++ {
		var prot int
		switch {
		case readOnly&(1<<i) != 0:
			prot = syscall.PROT_READ
		case inaccessible&(1<<i) != 0:
			prot = syscall.PROT_NONE
		default:
			continue
		}
		if err := syscall.Mprotect(mem[i*page : (i+1)*page], prot); err != nil {
			panic(err)
		}
	}
	fmt.Printf("base=%x\n", uintptr(unsafe.Pointer(&mem[0])))
	debug.SetPanicOnFault(os.Args[11] == "true")
	defer func() {
		if fault := recover(); fault != nil {
			if withAddr, ok := fault.(interface {
				runtime.Error
				Addr() uintptr
			}); ok {
				fmt.Printf("recovered=%x\n", withAddr.Addr())
				return
			}
			fmt.Printf("panic=%T: %v\n", fault, fault)
		}
	}()
	for i := range count {
		mem := mem[i*10*page : (i+1)*10*page]
		var index int
		switch size {
		case 1:
			index = mapPage8(view[uint8](mem, d, length), view[uint8](mem, a, length), view[uint8](mem, b, bLength), start)
		case 2:
			index = mapPage16(view[uint16](mem, d, length), view[uint16](mem, a, length), view[uint16](mem, b, bLength), start)
		case 4:
			index = mapPage32(view[uint32](mem, d, length), view[uint32](mem, a, length), view[uint32](mem, b, bLength), start)
		case 8:
			index = mapPage64(view[uint64](mem, d, length), view[uint64](mem, a, length), view[uint64](mem, b, bLength), start)
		}
		fmt.Printf("index=%d\n", index)
		length++
		bLength++
	}
}
`
