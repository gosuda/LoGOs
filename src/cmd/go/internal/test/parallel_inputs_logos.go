// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package test

import (
	"bytes"
	"context"
	"errors"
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

const (
	testInputWindow     = 64
	testInputMaxWorkers = 32
	testInputChunk      = 8
	testInputBatch      = 256
)

var testInputSlots = make(chan struct{}, min(runtime.GOMAXPROCS(0), runtime.NumCPU(), testInputMaxWorkers))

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

func isParallelTestInputOp(op []byte) (fileOp, valid bool) {
	switch len(op) {
	case 4:
		switch string(op) {
		case "open", "stat", "skip":
			return true, true
		}
	case 5:
		switch string(op) {
		case "open+", "stat+", "chdir":
			return true, true
		}
	case 6:
		if string(op) == "getenv" {
			return false, true
		}
	}
	return false, false
}

func fullTestInputWindow(ctx context.Context, log []byte) bool {
	if len(log) < testInputWindow*len("stat ") {
		return false
	}
	if testInputCanceled(ctx) != nil {
		return false
	}
	files := 0
	for len(log) > 0 {
		nl := bytes.IndexByte(log, '\n')
		var line []byte
		if nl < 0 {
			line = log
			log = nil
		} else {
			line = log[:nl]
			log = log[nl+1:]
		}
		if len(line) == 0 {
			continue
		}
		sp := bytes.IndexByte(line, ' ')
		if sp <= 0 {
			return false
		}
		fileOp, valid := isParallelTestInputOp(line[:sp])
		if !valid {
			return false
		}
		if fileOp {
			files++
			if files == testInputWindow {
				return testInputCanceled(ctx) == nil
			}
		}
	}
	return false
}

type testInput struct {
	op, name, check string
	id              cache.ActionID
	err             error
	skip            bool
	needsResolve    bool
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
	for i := range inputs {
		in := &inputs[i]
		if in.skip {
			continue
		}
		if in.err != nil {
			if cache.DebugTest {
				switch {
				case errors.Is(in.err, errBadTestInputs):
					_, _ = fmt.Fprintf(os.Stderr, "testcache: %s: input list malformed (%q)\n", pkg, in.name)
				case in.op == "skip":
					_, _ = fmt.Fprintf(os.Stderr, "testcache: %s: input directory %s: %s\n", pkg, in.name, in.err)
				default:
					_, _ = fmt.Fprintf(os.Stderr, "testcache: %s: input file %s: %s\n", pkg, in.name, in.err)
				}
			}
			return in.err
		}
		switch in.op {
		case "getenv":
			_, _ = fmt.Fprintf(h, "env %s %x\n", in.name, hashGetenv(in.name))
		case "open":
			_, _ = fmt.Fprintf(h, "open %s %x\n", in.name, in.id)
		case "stat":
			_, _ = fmt.Fprintf(h, "stat %s %x\n", in.name, in.id)
		case "chdir":
			_, _ = fmt.Fprintf(h, "chdir %s %x\n", in.name, in.id)
		default:
			_, _ = fmt.Fprintf(h, "%s %s %x\n", in.op, in.name, in.id)
		}
	}
	return nil
}

func computeTestInputsIDParallel(ctx context.Context, a *work.Action, testlog []byte, n int, save ...*bytes.Buffer) (cache.ActionID, error) {
	if n <= 1 {
		return computeTestInputsIDSerial(ctx, a, testlog, save...)
	}
	h := cache.NewHash("testInputs")
	_, _ = fmt.Fprintf(h, "env GODEBUG %x\n", hashGetenv("GODEBUG"))
	if cfg.DirectLogos {
		_, _ = fmt.Fprintf(h, "env GOPATH %x\n", hashGetenv("GOPATH"))
	}

	batchCap := min(testInputBatch, max(testInputWindow, len(testlog)/12+1))
	var workers, pending sync.WaitGroup
	jobs := make(chan []testInput, batchCap/testInputChunk+2)
	for range n {
		workers.Go(func() {
			for chunk := range jobs {
				if testInputCanceled(ctx) == nil {
					for i := range chunk {
						if chunk[i].needsResolve {
							chunk[i].resolve(ctx, a.Package.Root)
						}
						if testInputCanceled(ctx) != nil {
							break
						}
					}
				}
				pending.Done()
			}
		})
	}
	defer func() {
		close(jobs)
		workers.Wait()
	}()

	inputs := make([]testInput, 0, batchCap)
	sent := 0
	dispatch := func(force bool) {
		avail := len(inputs) - sent
		if avail >= testInputChunk || (force && avail > 0) {
			chunk := inputs[sent:]
			sent = len(inputs)
			pending.Add(1)
			jobs <- chunk
		}
	}
	flush := func() error {
		dispatch(true)
		pending.Wait()
		if err := testInputCanceled(ctx); err != nil {
			return err
		}
		err := writeTestInputs(h, a.Package.ImportPath, inputs)
		inputs = inputs[:0]
		sent = 0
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
			in.needsResolve = true
		}
		dispatch(false)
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
