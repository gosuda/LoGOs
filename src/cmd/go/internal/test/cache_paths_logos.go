// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package test

import (
	"path/filepath"
	"strings"
)

func testInputPath(pwd, name, root string) (string, bool) {
	if filepath.IsAbs(name) {
		if filepath.Separator == '\\' || root == "" {
			return name, true
		}
		return resolveTestInputPath(name, root)
	}
	if filepath.Separator == '\\' {
		return filepath.Join(pwd, name), true
	}
	path := strings.TrimSuffix(pwd, "/") + "/" + name
	if root == "" {
		return path, true
	}
	return resolveTestInputPath(path, root)
}

func resolveTestInputPath(path, root string) (string, bool) {
	if !filepath.IsAbs(path) || !hasDotDotElement(path) {
		return path, true
	}
	trimmed := strings.TrimRight(path, "/")
	if trimmed == "" {
		return path, true
	}
	dir, base := filepath.Split(trimmed)
	var result string
	if base == "." || base == ".." {
		result = resolveLongestExistingPrefix(trimmed)
	} else {
		parent := strings.TrimSuffix(dir, "/")
		if parent == "" {
			parent = "/"
		}
		result = resolveLongestExistingPrefix(parent)
		if !strings.HasSuffix(result, "/") {
			result += "/"
		}
		result += base
	}
	if strings.HasSuffix(path, "/") && !strings.HasSuffix(result, "/") {
		result += "/"
	}
	if hasDotDotElement(result) {
		return "", false
	}
	return result, true
}

func resolveLongestExistingPrefix(path string) string {
	suffix := ""
	for cur := path; ; {
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			if suffix == "" {
				return resolved
			}
			return strings.TrimSuffix(resolved, "/") + suffix
		}
		if cur == "/" {
			return path
		}
		dir, elem := filepath.Split(cur)
		suffix = "/" + elem + suffix
		cur = strings.TrimSuffix(dir, "/")
		if cur == "" {
			cur = "/"
		}
	}
}

func hasDotDotElement(path string) bool {
	for elem := range strings.SplitSeq(path, "/") {
		if elem == ".." {
			return true
		}
	}
	return false
}
