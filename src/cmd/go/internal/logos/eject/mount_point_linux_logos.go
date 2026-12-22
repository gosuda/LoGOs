// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build linux || android

package eject

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func isEjectMountPoint(path string) bool {
	if filepath.Dir(path) == path {
		return true
	}
	if data, err := os.ReadFile("/proc/self/mountinfo"); err == nil {
		return mountInfoHas(data, path)
	}
	return deviceMountPoint(path)
}

func mountInfoHas(info []byte, target string) bool {
	for line := range strings.SplitSeq(string(info), "\n") {
		fields := strings.Fields(line)
		if len(fields) > 4 && unescapeMountField(fields[4]) == target {
			return true
		}
	}
	return false
}

func unescapeMountField(field string) string {
	var out strings.Builder
	for i := 0; i < len(field); i++ {
		if field[i] == '\\' && i+3 < len(field) {
			if n, err := strconv.ParseInt(field[i+1:i+4], 8, 32); err == nil {
				out.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		out.WriteByte(field[i])
	}
	return out.String()
}
