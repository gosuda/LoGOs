// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package test

import (
	"bytes"
	"context"
	"fmt"
	"internal/godebug"
	"io"
	"os"
	"runtime"
	"sync"

	"cmd/go/internal/base"
	"cmd/go/internal/cache"
	"cmd/go/internal/cfg"
	"cmd/go/internal/search"
	"cmd/go/internal/work"
)

const testInputWindow = 32

var testInputSlots = make(chan struct{}, min(runtime.GOMAXPROCS(0), testInputWindow))

var traceTestInputHashes = godebug.New("gocachehash").Value() == "1"

func testInputCanceled(ctx context.Context) error {
	select {
	case <-base.Interrupted:
		return context.Canceled
	default:
		return ctx.Err()
	}
}

func computeTestInputsID(ctx context.Context, a *work.Action, testlog []byte, save ...*bytes.Buffer) (cache.ActionID, error) {
	select {
	case testInputSlots <- struct{}{}:
	case <-ctx.Done():
		return cache.ActionID{}, ctx.Err()
	case <-base.Interrupted:
		return cache.ActionID{}, context.Canceled
	}
	n := 1
	defer func() {
		for range n {
			<-testInputSlots
		}
	}()

	testlog = bytes.TrimPrefix(testlog, testlogMagic)
	if !traceTestInputHashes && cap(testInputSlots) > 1 && fullTestInputWindow(ctx, testlog) {
	borrow:
		for n < cap(testInputSlots) {
			select {
			case testInputSlots <- struct{}{}:
				n++
			default:
				break borrow
			}
		}
	}
	var id cache.ActionID
	var err error
	if n == 1 {
		id, err = computeTestInputsIDSerial(ctx, a, testlog, save...)
	} else {
		id, err = computeTestInputsIDParallel(ctx, a, testlog, n, save...)
	}
	if err == nil && len(save) != 0 && save[0] != nil {
		if err = omitSkippedTestInputs(ctx, a.Package.Root, a.Package.Dir, save[0]); err != nil {
			id = cache.ActionID{}
		}
	}
	return id, err
}

func fullTestInputWindow(ctx context.Context, log []byte) bool {
	if len(log) < testInputWindow*len("stat ") {
		return false
	}
	files := 0
	for line := range bytes.SplitSeq(log, []byte("\n")) {
		if testInputCanceled(ctx) != nil {
			return false
		}
		if len(line) == 0 {
			continue
		}
		op, _, ok := bytes.Cut(line, []byte(" "))
		if !ok {
			return false
		}
		switch string(op) {
		case "open", "open+", "stat", "stat+", "chdir", "skip":
			files++
			if files == testInputWindow {
				return true
			}
		case "getenv":
		default:
			return false
		}
	}
	return false
}

type testInput struct {
	op, name, check string
	id              cache.ActionID
	err             error
	skip            bool
}

func (in *testInput) resolve(ctx context.Context, root string) {
	if in.op == "skip" {
		in.err = checkTestInputDirSkipped(ctx, in.name, root)
		in.skip = in.err == nil
		return
	}
	check := in.check
	if check == "" {
		check = in.name
	}
	if in.op != "chdir" && (root == "" || search.InDir(check, root) == "") {
		in.skip = true
		return
	}
	if in.op == "open" {
		in.id, in.err = hashOpen(in.name)
	} else {
		in.id = hashStat(in.name)
	}
}

func writeTestInputs(h io.Writer, pkg string, inputs []testInput) error {
	for _, in := range inputs {
		if in.skip {
			continue
		}
		if in.err != nil {
			if cache.DebugTest {
				if in.err == errBadTestInputs {
					fmt.Fprintf(os.Stderr, "testcache: %s: input list malformed (%q)\n", pkg, in.name)
				} else {
					fmt.Fprintf(os.Stderr, "testcache: %s: input file %s: %s\n", pkg, in.name, in.err)
				}
			}
			return in.err
		}
		if in.op == "getenv" {
			fmt.Fprintf(h, "env %s %x\n", in.name, hashGetenv(in.name))
		} else {
			fmt.Fprintf(h, "%s %s %x\n", in.op, in.name, in.id)
		}
	}
	return nil
}

func computeTestInputsIDParallel(ctx context.Context, a *work.Action, testlog []byte, n int, save ...*bytes.Buffer) (cache.ActionID, error) {
	h := cache.NewHash("testInputs")
	fmt.Fprintf(h, "env GODEBUG %x\n", hashGetenv("GODEBUG"))
	if cfg.DirectLogos {
		fmt.Fprintf(h, "env GOPATH %x\n", hashGetenv("GOPATH"))
	}

	var workers, pending sync.WaitGroup
	jobs := make(chan *testInput, testInputWindow)
	for range n {
		workers.Go(func() {
			for in := range jobs {
				if testInputCanceled(ctx) == nil {
					in.resolve(ctx, a.Package.Root)
				}
				pending.Done()
			}
		})
	}
	defer func() {
		close(jobs)
		workers.Wait()
	}()

	inputs := make([]testInput, 0, testInputWindow)
	flush := func() error {
		pending.Wait()
		if err := testInputCanceled(ctx); err != nil {
			return err
		}
		err := writeTestInputs(h, a.Package.ImportPath, inputs)
		inputs = inputs[:0]
		return err
	}
	log := newTestInputLog(a.Package.Root, save)
	pwd := a.Package.Dir
	for line := range bytes.SplitSeq(testlog, []byte("\n")) {
		if err := testInputCanceled(ctx); err != nil {
			return cache.ActionID{}, err
		}
		if len(line) == 0 {
			continue
		}
		op, name, ok := log.parse(line)
		if !ok {
			inputs = append(inputs, testInput{name: string(line), err: errBadTestInputs})
			return cache.ActionID{}, flush()
		}
		inputs = append(inputs, testInput{op: op, name: name})
		in := &inputs[len(inputs)-1]
		switch op {
		case "getenv":
		case "chdir", "stat", "open", "skip":
			if op == "chdir" {
				pwd = name
			} else if op != "skip" {
				if in.name, in.check, ok = testInputPath(pwd, name, a.Package.Root); !ok {
					in.name, in.err = string(line), errBadTestInputs
					return cache.ActionID{}, flush()
				}
			}
			pending.Add(1)
			jobs <- in
		}
		if len(inputs) == cap(inputs) {
			if err := flush(); err != nil {
				return cache.ActionID{}, err
			}
		}
	}
	if err := flush(); err != nil {
		return cache.ActionID{}, err
	}
	return h.Sum(), nil
}
