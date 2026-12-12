// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package test

import (
	"runtime"
	"strings"

	"cmd/go/internal/cfg"
	"cmd/go/internal/work"
)

func logosAppendTestEnv(env []string) []string {
	if !cfg.Logos {
		return env
	}
	env = append(env, work.LogosTargetArchEnv()...)
	env = append(env, cfg.LogosGOPATHEnv()...)
	return append(env, cfg.LogosOptLevelEnv()...)
}

func logosInheritedTestEnv(name string) (string, bool) {
	// LOGOS_OPT_LEVEL carries the host's effective level into the test
	// binary through logosAppendTestEnv, but it must not enter the test
	// cache key: the level already shapes the binary through its build
	// flags, so hashing it here only mints a new cache entry after a
	// level change with identical sources. No test binary branches on
	// it; it only selects build flags. In plain Go mode the variable
	// selects nothing, so a test that reads it must keep the normal
	// environment-based cache invalidation. The GOPATH entry that
	// logosAppendTestEnv adds is part of what the test binary sees, so a
	// test that reads GOPATH is keyed on that value.
	if cfg.Logos && (name == "LOGOS_OPT_LEVEL" || runtime.GOOS == "windows" && strings.EqualFold(name, "LOGOS_OPT_LEVEL")) {
		return "", false
	}
	if name == "GOPATH" || runtime.GOOS == "windows" && strings.EqualFold(name, "GOPATH") {
		if env := cfg.LogosGOPATHEnv(); len(env) != 0 {
			return strings.CutPrefix(env[0], "GOPATH=")
		}
	}
	for i := len(cfg.OrigEnv) - 1; i >= 0; i-- {
		key, value, ok := strings.Cut(cfg.OrigEnv[i], "=")
		if ok && (key == name || runtime.GOOS == "windows" && strings.EqualFold(key, name)) {
			return value, true
		}
	}
	return "", false
}
