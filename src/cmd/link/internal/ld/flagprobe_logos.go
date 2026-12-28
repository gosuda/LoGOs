// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ld

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"

	"cmd/internal/sys"
)

var logosProbeSeq atomic.Uint64

func logosProbeCacheDir() string {
	if d := os.Getenv("GOCACHE"); d != "" {
		if d == "off" {
			return ""
		}
		return filepath.Join(d, "logos-linkprobe-v1")
	}
	if d, err := os.UserCacheDir(); err == nil && d != "" {
		return filepath.Join(d, "go-build", "logos-linkprobe-v1")
	}
	return ""
}

func logosNormalizeProbeFlag(flag string) string {
	if *flagTmpdir != "" && strings.HasPrefix(flag, "@") {
		cleanTmp := filepath.Clean(*flagTmpdir)
		cleanPath := filepath.Clean(flag[1:])
		if cleanPath == filepath.Join(cleanTmp, "response") {
			return "@$TMPDIR/response"
		}
	}
	return flag
}

func logosProbeCacheKey(linker string, probeFlags []string) string {
	prog := linker
	if !filepath.IsAbs(prog) {
		lp, err := exec.LookPath(prog)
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
	h := sha256.New()
	tok := func(s string) {
		h.Write([]byte(s))
		h.Write([]byte{0})
	}
	tok("logos-linkprobe-v1")
	tok(prog)
	tok(strconv.FormatInt(st.Size(), 10))
	tok(strconv.FormatInt(st.ModTime().UnixNano(), 10))
	for _, f := range probeFlags {
		tok(f)
	}
	for _, k := range []string{
		"PATH",
		"COMPILER_PATH",
		"LIBRARY_PATH",
		"GCC_EXEC_PREFIX",
		"SDKROOT",
		"DEVELOPER_DIR",
		"MACOSX_DEPLOYMENT_TARGET",
		"CCC_OVERRIDE_OPTIONS",
		"LOGOS_RELINK_CC",
	} {
		tok(k + "=" + os.Getenv(k))
	}
	return hex.EncodeToString(h.Sum(nil))
}

func logosWriteProbeCache(cacheDir, cacheKey string, val byte) {
	if cacheDir == "" || cacheKey == "" {
		return
	}
	if err := os.MkdirAll(cacheDir, 0o777); err != nil {
		return
	}
	tmp, err := os.CreateTemp(cacheDir, "probe-*")
	if err != nil {
		return
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write([]byte{val}); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return
	}
	if err := os.Rename(tmpName, filepath.Join(cacheDir, cacheKey)); err != nil {
		os.Remove(tmpName)
	}
}

func logosLinkerFlagSupported(arch *sys.Arch, linker, altLinker, flag string) bool {
	flags := hostlinkArchArgs(arch)
	moreFlags := trimLinkerArgv(append(ldflag, flagExtldflags...))
	flags = append(flags, moreFlags...)
	if altLinker != "" {
		flags = append(flags, "-fuse-ld="+altLinker)
	}
	keyFlags := append(append([]string(nil), flags...), logosNormalizeProbeFlag(flag))
	cacheDir := logosProbeCacheDir()
	cacheKey := ""
	if cacheDir != "" {
		cacheKey = logosProbeCacheKey(linker, keyFlags)
		if cacheKey != "" {
			if raw, err := os.ReadFile(filepath.Join(cacheDir, cacheKey)); err == nil && len(raw) == 1 {
				switch raw[0] {
				case '1':
					return true
				case '0':
					return false
				}
			}
		}
	}

	createTrivialCOnce.Do(func() {
		src := filepath.Join(*flagTmpdir, "trivial.c")
		if err := os.WriteFile(src, []byte("int main() { return 0; }"), 0666); err != nil {
			Errorf("WriteFile trivial.c failed: %v", err)
		}
	})

	seq := logosProbeSeq.Add(1)
	trivialPath := filepath.Join(*flagTmpdir, "trivial.c")
	outPath := filepath.Join(*flagTmpdir, "probe-"+strconv.FormatUint(seq, 10)+".out")
	defer os.Remove(outPath)

	runFlags := append(flags, "-o", outPath, flag, trivialPath)
	cmd := exec.Command(linker, runFlags...)
	cmd.Env = append([]string{"LC_ALL=C"}, os.Environ()...)
	out, err := cmd.CombinedOutput()
	supported := err == nil && !bytes.Contains(out, []byte("unrecognized")) && !bytes.Contains(out, []byte("unknown"))
	if supported {
		logosWriteProbeCache(cacheDir, cacheKey, '1')
	} else if cmd.ProcessState != nil {
		// Cache negative probe decisions once the driver process actually ran and rejected the flag
		// (e.g. -Qunused-arguments on GCC or -no-pie on Clang), avoiding repeated failed spawns.
		logosWriteProbeCache(cacheDir, cacheKey, '0')
	}
	return supported
}
