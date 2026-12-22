// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package test

import (
	"path/filepath"
	"strings"

	"cmd/go/internal/str"
)

func testInputPath(pwd, name, root string) (string, bool) {
	if filepath.IsAbs(name) {
		return name, true
	}
	if filepath.Separator == '\\' {
		return filepath.Join(pwd, name), true
	}
	path := strings.TrimSuffix(pwd, "/") + "/" + name
	if root != "" && strings.Contains(name, "..") && !str.HasFilePathPrefix(filepath.Clean(path), root) {
		return "", false
	}
	return path, true
}
