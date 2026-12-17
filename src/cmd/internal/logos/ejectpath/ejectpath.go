// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ejectpath

import (
	"strings"

	"cmd/internal/logos/strcompat"
)

const SupportModule = "github.com/gosuda/loGos/rt"

func SupportRelPath(path string) (string, bool) {
	rest, ok := strings.CutPrefix(path, "logos/")
	if !ok || rest == "" {
		return "", false
	}
	root, sub, _ := strings.Cut(rest, "/")
	switch root {
	case "rt":
		return sub, true
	case "arena", "sync":
		return rest, true
	}
	return path, true
}

func Remap(path string) string {
	if path == "internal/jsonscan" {
		return SupportModule + "/internal/jsonscan"
	}
	rel, ok := SupportRelPath(path)
	switch {
	case !ok:
		return path
	case rel == "":
		return SupportModule
	default:
		return SupportModule + "/" + rel
	}
}

func ImportVisible(from, to string) bool {
	from, to = Remap(from), Remap(to)
	if strings.HasPrefix(to, "vendor/") || strings.Contains(to, "/vendor/") {
		return false
	}
	if to == "internal" || strings.HasPrefix(to, "internal/") {
		return false
	}
	parent, _, found := strcompat.CutLast(to+"/", "/internal/")
	return !found || from == parent || strings.HasPrefix(from, parent+"/")
}
