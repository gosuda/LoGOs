// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package test

import (
	"cmd/go/internal/search"
	"path/filepath"
	"strings"
)

func testInputJoin(pwd, name string) string {
	if filepath.IsAbs(name) {
		return name
	}
	if filepath.Separator == '\\' {
		return filepath.Join(pwd, name)
	}
	return strings.TrimSuffix(pwd, "/") + "/" + name
}

func testInputPath(pwd, name, root string) (string, string, bool) {
	path := testInputJoin(pwd, name)
	if root == "" || filepath.Separator == '\\' && !filepath.IsAbs(name) {
		return path, path, true
	}
	return resolveTestInputPath(path, root)
}

func resolveTestInputPath(path, root string) (string, string, bool) {
	if !filepath.IsAbs(path) || !hasDotDotElement(path) {
		return path, path, true
	}
	trimmed := strings.TrimRight(path, "/")
	if trimmed == "" {
		return path, path, true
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
		return "", "", false
	}
	if search.InDir(result, root) == "" && pathEscapesRoot(path, root) {
		return "", "", false
	}
	return path, result, true
}

func pathEscapesRoot(path, root string) bool {
	if root == "" || !hasDotDotElement(path) {
		return false
	}
	if !lexicallyInRoot(path, root) {
		return false
	}
	return !lexicallyInRoot(filepath.Clean(path), root)
}

func lexicallyInRoot(path, root string) bool {
	root = filepath.Clean(root)
	if path == root {
		return true
	}
	if strings.HasSuffix(root, "/") {
		return strings.HasPrefix(path, root)
	}
	return strings.HasPrefix(path, root+"/")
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
