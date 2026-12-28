// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package work

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"cmd/go/internal/cache"
	"cmd/go/internal/cfg"
	"cmd/internal/pathcache"
)

const logosGccIDCacheDir = "logos-gccid-v1"

type logosGccIDDiskEntry struct {
	ID      string `json:"id"`
	Exe     string `json:"exe,omitempty"`
	ExeStat string `json:"exe_stat,omitempty"`
}

func logosGccIDCacheRoot() string {
	if d := os.Getenv("GOCACHE"); d != "" {
		if d == "off" {
			return ""
		}
		return d
	}
	cacheRoot, _, _ := cache.DefaultDir()
	if cacheRoot == "" || cacheRoot == "off" {
		return ""
	}
	return cacheRoot
}

// logosCallerIsGccCompilerID reports whether gccToolIDArgs was invoked as the
// cache-miss fallback of Builder.gccCompilerIDArgs, which already maintains
// and validates its own disk record and expects a live driver probe on miss.
func logosCallerIsGccCompilerID() bool {
	var pcs [6]uintptr
	n := runtime.Callers(2, pcs[:])
	frames := runtime.CallersFrames(pcs[:n])
	for {
		fr, more := frames.Next()
		if strings.HasSuffix(fr.Function, ".gccCompilerIDArgs") {
			return true
		}
		if !more {
			break
		}
	}
	return false
}

func logosGccIDDiskPath(b *Builder, memKey string, compiler []string, language string) string {
	if memKey == "" || cfg.BuildN || len(cfg.BuildToolexec) != 0 || len(compiler) == 0 {
		return ""
	}
	cacheRoot := logosGccIDCacheRoot()
	if cacheRoot == "" {
		return ""
	}
	prog := compiler[0]
	if !filepath.IsAbs(prog) {
		lp, err := pathcache.LookPath(prog)
		if err != nil {
			return ""
		}
		prog = lp
	}
	if resolved, err := filepath.EvalSymlinks(prog); err == nil {
		prog = resolved
	}
	st, err := os.Stat(prog)
	if err != nil || !st.Mode().IsRegular() {
		return ""
	}
	workDir := ""
	if b != nil {
		workDir = b.WorkDir
	}
	normArgs := logosFlagKeyArgs(compiler, workDir)

	h := sha256.New()
	writeTok := func(s string) {
		h.Write([]byte(s))
		h.Write([]byte{0})
	}
	writeTok("logos-gccid-v1")
	writeTok(memKey)
	writeTok(prog)
	writeTok(statString(st))
	writeTok(language)
	for _, arg := range normArgs[1:] {
		writeTok(arg)
	}
	for _, envKey := range []string{
		"PATH",
		"COMPILER_PATH",
		"GCC_EXEC_PREFIX",
		"SDKROOT",
		"DEVELOPER_DIR",
		"CCC_OVERRIDE_OPTIONS",
	} {
		writeTok(envKey + "=" + os.Getenv(envKey))
	}
	sum := hex.EncodeToString(h.Sum(nil))
	return filepath.Join(cacheRoot, logosGccIDCacheDir, sum+".json")
}

func logosLoadGccToolIDDisk(b *Builder, memKey string, compiler []string, language string) (id, exe string, ok bool) {
	if memKey == "" || logosCallerIsGccCompilerID() {
		return "", "", false
	}
	p := logosGccIDDiskPath(b, memKey, compiler, language)
	if p == "" {
		return "", "", false
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return "", "", false
	}
	var entry logosGccIDDiskEntry
	if err := json.Unmarshal(raw, &entry); err != nil || entry.ID == "" {
		return "", "", false
	}
	if entry.Exe != "" {
		st, err := os.Stat(entry.Exe)
		if err != nil || !st.Mode().IsRegular() || statString(st) != entry.ExeStat {
			return "", "", false
		}
	}
	return entry.ID, entry.Exe, true
}

func logosStoreGccToolIDDisk(b *Builder, memKey string, compiler []string, language, id, exe string) {
	if memKey == "" || id == "" {
		return
	}
	p := logosGccIDDiskPath(b, memKey, compiler, language)
	if p == "" {
		return
	}
	entry := logosGccIDDiskEntry{ID: id, Exe: exe}
	if exe != "" {
		st, err := os.Stat(exe)
		if err != nil || !st.Mode().IsRegular() {
			return
		}
		entry.ExeStat = statString(st)
	}
	raw, err := json.Marshal(entry)
	if err != nil {
		return
	}
	dir := filepath.Dir(p)
	if err := os.MkdirAll(dir, 0o777); err != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, "gccid-*")
	if err != nil {
		return
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return
	}
	if err := os.Rename(tmpName, p); err != nil {
		os.Remove(tmpName)
	}
}
