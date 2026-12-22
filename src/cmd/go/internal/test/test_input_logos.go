// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"cmd/go/internal/search"
)

const testInputOmitMin = 32

var (
	testInputDirScanBatch = 1024
	testInputDirScanLimit = 1 << 16
)

var errTestInputsMoved = errors.New("omitted test inputs may now be under the module root")

type testInputLog struct {
	root    string
	prevDir string
	save    *bytes.Buffer
}

func newTestInputLog(root string, save []*bytes.Buffer) testInputLog {
	log := testInputLog{root: root}
	if len(save) != 0 && save[0] != nil {
		log.save = save[0]
		log.save.Write(testlogMagic)
	}
	return log
}

func (log *testInputLog) parse(line []byte) (op, name string, ok bool) {
	op, name, ok = strings.Cut(string(line), " ")
	if !ok {
		return
	}
	switch op {
	case "getenv", "skip":
	case "chdir":
		log.prevDir = ""
	case "stat+", "open+":
		dir, _ := filepath.Split(name)
		if log.save != nil || log.prevDir == "" || dir != "" {
			return "", "", false
		}
		return op[:len(op)-1], log.prevDir + name, true
	case "stat", "open":
		dir, base := filepath.Split(name)
		if log.save != nil && len(dir) > 1 && dir == log.prevDir && filepath.VolumeName(base) == "" {
			log.save.WriteString(op)
			log.save.WriteString("+ ")
			log.save.WriteString(base)
			log.save.WriteByte('\n')
			return
		}
		log.prevDir = dir
	default:
		return "", "", false
	}
	if log.save != nil {
		log.save.Write(line)
		log.save.WriteByte('\n')
	}
	return
}

func omitSkippedTestInputs(ctx context.Context, root, dir string, saved *bytes.Buffer) error {
	if root == "" {
		return nil
	}
	lines := bytes.TrimPrefix(saved.Bytes(), testlogMagic)
	counts := make(map[string]int)
	eachTestInput(lines, dir, func(_, _, parent string) {
		if parent != "" {
			counts[parent]++
		}
	})
	var canceled error
	maps.DeleteFunc(counts, func(parent string, n int) bool {
		if n < testInputOmitMin {
			return true
		}
		skipped, err := testInputDirSkipped(ctx, parent, root)
		if err != nil {
			canceled = err
		}
		return !skipped
	})
	if canceled != nil {
		return canceled
	}
	if len(counts) == 0 {
		return nil
	}
	out := new(bytes.Buffer)
	log := newTestInputLog(root, []*bytes.Buffer{out})
	for _, parent := range slices.Sorted(maps.Keys(counts)) {
		log.parse([]byte("skip " + parent))
	}
	eachTestInput(lines, dir, func(op, name, parent string) {
		if _, ok := counts[parent]; !ok {
			log.parse([]byte(op + " " + name))
		}
	})
	saved.Reset()
	saved.Write(out.Bytes())
	return nil
}

func eachTestInput(lines []byte, pwd string, visit func(op, name, parent string)) {
	var log testInputLog
	for line := range bytes.SplitSeq(lines, []byte("\n")) {
		op, name, ok := log.parse(line)
		if !ok {
			continue
		}
		parent := ""
		switch op {
		case "chdir":
			pwd = name
		case "stat", "open":
			path := testInputJoin(pwd, name)
			if d := filepath.Dir(path); d != path && filepath.IsAbs(path) && path == filepath.Clean(path) && !hasDotDotElement(name) {
				parent = d
			}
		}
		visit(op, name, parent)
	}
}

func testInputDirSkipped(ctx context.Context, dir, root string) (bool, error) {
	xroot, err := filepath.EvalSymlinks(root)
	if err != nil {
		xroot = root
	}
	if search.InDir(dir, root) != "" || search.InDir(filepath.Dir(root), dir) == "." || search.InDir(filepath.Dir(xroot), dir) == "." {
		return false, nil
	}
	info, err := os.Stat(dir)
	if err != nil {
		return errors.Is(err, fs.ErrNotExist), nil
	}
	if !info.IsDir() {
		return true, nil
	}
	f, err := os.Open(dir)
	if err != nil {
		return false, nil
	}
	defer f.Close()
	for n := 0; ; {
		if err := testInputCanceled(ctx); err != nil {
			return false, err
		}
		entries, err := f.ReadDir(testInputDirScanBatch)
		for _, e := range entries {
			if e.Type()&(fs.ModeSymlink|fs.ModeIrregular) != 0 && search.InDir(filepath.Join(dir, e.Name()), root) != "" {
				return false, nil
			}
		}
		if err != nil {
			return errors.Is(err, io.EOF), nil
		}
		if n += len(entries); n > testInputDirScanLimit {
			return false, nil
		}
	}
}

func checkTestInputDirSkipped(ctx context.Context, dir, root string) error {
	if root == "" {
		return nil
	}
	skipped, err := testInputDirSkipped(ctx, dir, root)
	if err == nil && !skipped {
		err = errTestInputsMoved
	}
	return err
}
