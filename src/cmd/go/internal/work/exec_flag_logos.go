// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package work

import (
	"path/filepath"
	"slices"
	"strings"
)

func logosFlagKeyArgs(args []string, workDir string) []string {
	if workDir == "" {
		return args
	}
	workDir = filepath.Clean(workDir)
	key := slices.Clone(args)
	for i, arg := range key {
		key[i] = strings.ReplaceAll(arg, workDir, "$WORK")
	}
	return key
}
