// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package test

import (
	"bytes"
	"path/filepath"
	"strings"
)

// A replay log must preserve the spelling and order of file operations even
// outside the root: any path component could become a symlink into the root.
// Only the directory prefix shared with the previous file is redundant.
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
	case "getenv":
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
