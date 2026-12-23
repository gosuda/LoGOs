// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var swigVersionRE = regexp.MustCompile(`[vV]ersion +(\d+)([.]\d+)?([.]\d+)?`)

func hasWorkingSwig() bool {
	swig, err := exec.LookPath("swig")
	if err != nil {
		return false
	}
	lib, err := exec.Command(swig, "-go", "-swiglib").Output()
	if err != nil {
		return false
	}
	if _, err := os.Stat(filepath.Join(strings.TrimSpace(string(lib)), "go")); err != nil {
		return false
	}
	out, err := exec.Command(swig, "-version").CombinedOutput()
	if err != nil {
		return false
	}
	return swigVersionOK(out)
}

func swigVersionOK(out []byte) bool {
	m := swigVersionRE.FindSubmatch(out)
	if m == nil {
		return true
	}
	var parts [3]int
	for i, b := range [][]byte{m[1], m[2], m[3]} {
		if len(b) == 0 {
			continue
		}
		if i > 0 {
			b = b[1:]
		}
		n, err := strconv.Atoi(string(b))
		if err != nil {
			return true
		}
		parts[i] = n
	}
	major, minor, patch := parts[0], parts[1], parts[2]
	return major > 3 || (major == 3 && (minor > 0 || patch >= 6))
}
