// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ld

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"cmd/internal/sys"
)

var (
	logosProbeSeq       atomic.Uint64
	logosDriverProgMemo sync.Map
)

const logosProbeCacheVersion = "logos-linkprobe-v2"

type logosProbeCacheEntry struct {
	Supported  bool   `json:"supported"`
	LinkerPath string `json:"linker_path"`
	RealPath   string `json:"real_path"`
	Size       int64  `json:"size"`
	ModNano    int64  `json:"mod_nano"`
	FromSearch string `json:"from_search,omitempty"`
}

type logosDriverProgMemoEntry struct {
	printed string
	ok      bool
}

func logosProbeCacheDir() string {
	if d := os.Getenv("GOCACHE"); d != "" {
		if d == "off" {
			return ""
		}
		return filepath.Join(d, logosProbeCacheVersion)
	}
	if d, err := os.UserCacheDir(); err == nil && d != "" {
		return filepath.Join(d, "go-build", logosProbeCacheVersion)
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

type logosLinkerRouting struct {
	routingArgs []string
	bDirs       []string
	ldPathSpec  string
	fuseSpec    string
}

func logosExtractLinkerRouting(rawFlags []string) logosLinkerRouting {
	var r logosLinkerRouting
	for i := 0; i < len(rawFlags); i++ {
		arg := rawFlags[i]
		switch {
		case arg == "-B" && i+1 < len(rawFlags):
			dir := rawFlags[i+1]
			r.bDirs = append(r.bDirs, dir)
			r.routingArgs = append(r.routingArgs, "-B", dir)
			i++
		case strings.HasPrefix(arg, "-B") && len(arg) > 2:
			dir := arg[2:]
			r.bDirs = append(r.bDirs, dir)
			r.routingArgs = append(r.routingArgs, arg)
		case arg == "--ld-path" && i+1 < len(rawFlags):
			r.ldPathSpec = rawFlags[i+1]
			r.fuseSpec = ""
			r.routingArgs = append(r.routingArgs, "--ld-path="+r.ldPathSpec)
			i++
		case strings.HasPrefix(arg, "--ld-path="):
			r.ldPathSpec = strings.TrimPrefix(arg, "--ld-path=")
			r.fuseSpec = ""
			r.routingArgs = append(r.routingArgs, arg)
		case strings.HasPrefix(arg, "-fuse-ld="):
			r.fuseSpec = strings.TrimPrefix(arg, "-fuse-ld=")
			r.ldPathSpec = ""
			r.routingArgs = append(r.routingArgs, arg)
		case (arg == "-arch" || arg == "-target" || arg == "--target" || arg == "--sysroot" || arg == "-isysroot" || arg == "--gcc-toolchain") && i+1 < len(rawFlags):
			r.routingArgs = append(r.routingArgs, arg, rawFlags[i+1])
			i++
		case strings.HasPrefix(arg, "-target=") || strings.HasPrefix(arg, "--target=") ||
			strings.HasPrefix(arg, "--sysroot=") || strings.HasPrefix(arg, "--gcc-toolchain=") ||
			arg == "-m32" || arg == "-m64":
			r.routingArgs = append(r.routingArgs, arg)
		}
	}
	return r
}

func logosResolveRegularExecutable(p string) (cleanPath, realPath string, size, modNano int64, ok bool) {
	if p == "" {
		return "", "", 0, 0, false
	}
	cleanPath = filepath.Clean(p)
	realPath = cleanPath
	if resolved, err := filepath.EvalSymlinks(cleanPath); err == nil {
		realPath = filepath.Clean(resolved)
	}
	st, err := os.Stat(realPath)
	if err != nil || !st.Mode().IsRegular() {
		return "", "", 0, 0, false
	}
	return cleanPath, realPath, st.Size(), st.ModTime().UnixNano(), true
}

func logosSearchLinkerInDirs(name string, bDirs []string) (string, bool) {
	if name == "" {
		return "", false
	}
	checkDir := func(dir string) (string, bool) {
		if dir == "" {
			return "", false
		}
		cand := filepath.Join(dir, name)
		st, err := os.Stat(cand)
		if err == nil && st.Mode().IsRegular() && (runtime.GOOS == "windows" || st.Mode()&0o111 != 0) {
			return filepath.Clean(cand), true
		}
		if runtime.GOOS == "windows" && !strings.HasSuffix(strings.ToLower(name), ".exe") {
			candExe := cand + ".exe"
			if st, err := os.Stat(candExe); err == nil && st.Mode().IsRegular() {
				return filepath.Clean(candExe), true
			}
		}
		return "", false
	}
	for _, dir := range bDirs {
		if found, ok := checkDir(dir); ok {
			return found, true
		}
	}
	for _, dir := range filepath.SplitList(os.Getenv("COMPILER_PATH")) {
		if found, ok := checkDir(dir); ok {
			return found, true
		}
	}
	if lp, err := exec.LookPath(name); err == nil {
		return filepath.Clean(lp), true
	}
	return "", false
}

func logosIsDirectLinkerBinary(prog string) bool {
	base := strings.ToLower(filepath.Base(prog))
	base = strings.TrimSuffix(base, ".exe")
	return base == "ld" || base == "lld" || base == "lld-link" || base == "wasm-ld" ||
		strings.HasPrefix(base, "ld.") || strings.HasPrefix(base, "ld64") ||
		strings.HasSuffix(base, "-ld") || strings.Contains(base, "-ld.")
}

func logosQueryDriverProgName(driverArg, driverReal string, driverSize, driverModNano int64, routingArgs []string, progName string) (string, bool) {
	var keyBuf strings.Builder
	keyBuf.WriteString(driverReal)
	keyBuf.WriteByte(0)
	keyBuf.WriteString(strconv.FormatInt(driverSize, 10))
	keyBuf.WriteByte(0)
	keyBuf.WriteString(strconv.FormatInt(driverModNano, 10))
	keyBuf.WriteByte(0)
	for _, a := range routingArgs {
		keyBuf.WriteString(a)
		keyBuf.WriteByte(0)
	}
	for _, envK := range []string{"PATH", "COMPILER_PATH", "GCC_EXEC_PREFIX", "SDKROOT", "DEVELOPER_DIR", "LOGOS_RELINK_CC"} {
		keyBuf.WriteString(envK)
		keyBuf.WriteByte('=')
		keyBuf.WriteString(os.Getenv(envK))
		keyBuf.WriteByte(0)
	}
	keyBuf.WriteString(progName)
	memoKey := keyBuf.String()

	if cached, ok := logosDriverProgMemo.Load(memoKey); ok {
		e := cached.(logosDriverProgMemoEntry)
		return e.printed, e.ok
	}

	args := make([]string, 0, len(routingArgs)+1)
	args = append(args, routingArgs...)
	args = append(args, "--print-prog-name="+progName)
	cmd := exec.Command(driverArg, args...)
	cmd.Env = append([]string{"LC_ALL=C"}, os.Environ()...)
	out, err := cmd.Output()
	if err != nil {
		logosDriverProgMemo.Store(memoKey, logosDriverProgMemoEntry{})
		return "", false
	}
	printed := strings.TrimSpace(string(out))
	if printed == "" || strings.ContainsAny(printed, "\r\n") {
		logosDriverProgMemo.Store(memoKey, logosDriverProgMemoEntry{})
		return "", false
	}
	res := logosDriverProgMemoEntry{printed: printed, ok: true}
	logosDriverProgMemo.Store(memoKey, res)
	return printed, true
}

func logosResolvePrintedLinker(printed, driverReal string, bDirs []string) (entry logosProbeCacheEntry, ok bool) {
	if filepath.IsAbs(printed) || strings.ContainsAny(printed, `/\`) {
		cleanP, realP, sz, mod, ok := logosResolveRegularExecutable(printed)
		if !ok || realP == driverReal {
			return logosProbeCacheEntry{}, false
		}
		return logosProbeCacheEntry{
			LinkerPath: cleanP,
			RealPath:   realP,
			Size:       sz,
			ModNano:    mod,
		}, true
	}
	found, ok := logosSearchLinkerInDirs(printed, bDirs)
	if !ok {
		return logosProbeCacheEntry{}, false
	}
	cleanP, realP, sz, mod, ok := logosResolveRegularExecutable(found)
	if !ok || realP == driverReal {
		return logosProbeCacheEntry{}, false
	}
	return logosProbeCacheEntry{
		LinkerPath: cleanP,
		RealPath:   realP,
		Size:       sz,
		ModNano:    mod,
		FromSearch: printed,
	}, true
}

func logosEstablishUnderlyingLinker(driverArg, driverReal string, driverSize, driverModNano int64, routing logosLinkerRouting) (logosProbeCacheEntry, bool) {
	if routing.ldPathSpec != "" {
		if filepath.IsAbs(routing.ldPathSpec) || strings.ContainsAny(routing.ldPathSpec, `/\`) {
			cleanP, realP, sz, mod, ok := logosResolveRegularExecutable(routing.ldPathSpec)
			if !ok {
				return logosProbeCacheEntry{}, false
			}
			return logosProbeCacheEntry{
				LinkerPath: cleanP,
				RealPath:   realP,
				Size:       sz,
				ModNano:    mod,
			}, true
		}
		if printed, ok := logosQueryDriverProgName(driverArg, driverReal, driverSize, driverModNano, routing.routingArgs, routing.ldPathSpec); ok {
			return logosResolvePrintedLinker(printed, driverReal, routing.bDirs)
		}
		return logosResolvePrintedLinker(routing.ldPathSpec, driverReal, routing.bDirs)
	}

	if routing.fuseSpec != "" {
		if filepath.IsAbs(routing.fuseSpec) || strings.ContainsAny(routing.fuseSpec, `/\`) {
			cleanP, realP, sz, mod, ok := logosResolveRegularExecutable(routing.fuseSpec)
			if !ok {
				return logosProbeCacheEntry{}, false
			}
			return logosProbeCacheEntry{
				LinkerPath: cleanP,
				RealPath:   realP,
				Size:       sz,
				ModNano:    mod,
			}, true
		}
		altProg := routing.fuseSpec
		if altProg != "ld" && !strings.HasPrefix(altProg, "ld.") {
			altProg = "ld." + altProg
		}
		if printed, ok := logosQueryDriverProgName(driverArg, driverReal, driverSize, driverModNano, routing.routingArgs, altProg); ok {
			if entry, ok := logosResolvePrintedLinker(printed, driverReal, routing.bDirs); ok {
				return entry, true
			}
		}
		// Clang on Darwin/Windows honors -fuse-ld=<flavor> when querying --print-prog-name=ld
		// (e.g. returning ld64.lld or lld-link). Reject fallback plain "ld" when a non-bfd flavor was requested.
		if printed, ok := logosQueryDriverProgName(driverArg, driverReal, driverSize, driverModNano, routing.routingArgs, "ld"); ok {
			if entry, ok := logosResolvePrintedLinker(printed, driverReal, routing.bDirs); ok {
				wantFlavor := strings.ToLower(routing.fuseSpec)
				base := strings.ToLower(filepath.Base(entry.RealPath))
				origBase := strings.ToLower(filepath.Base(entry.LinkerPath))
				if wantFlavor == "ld" || wantFlavor == "bfd" || strings.Contains(base, wantFlavor) || strings.Contains(origBase, wantFlavor) {
					return entry, true
				}
			}
		}
		return logosProbeCacheEntry{}, false
	}

	if logosIsDirectLinkerBinary(driverArg) || logosIsDirectLinkerBinary(driverReal) {
		cleanP, realP, sz, mod, ok := logosResolveRegularExecutable(driverReal)
		if !ok {
			return logosProbeCacheEntry{}, false
		}
		return logosProbeCacheEntry{
			LinkerPath: cleanP,
			RealPath:   realP,
			Size:       sz,
			ModNano:    mod,
		}, true
	}

	printed, ok := logosQueryDriverProgName(driverArg, driverReal, driverSize, driverModNano, routing.routingArgs, "ld")
	if !ok {
		return logosProbeCacheEntry{}, false
	}
	return logosResolvePrintedLinker(printed, driverReal, routing.bDirs)
}

func logosValidateProbeCacheEntry(entry logosProbeCacheEntry, bDirs []string) bool {
	if entry.LinkerPath == "" || entry.RealPath == "" {
		return false
	}
	if entry.FromSearch != "" {
		found, ok := logosSearchLinkerInDirs(entry.FromSearch, bDirs)
		if !ok || found != entry.LinkerPath {
			return false
		}
	}
	cleanP, realP, sz, mod, ok := logosResolveRegularExecutable(entry.LinkerPath)
	if !ok {
		return false
	}
	return cleanP == entry.LinkerPath && realP == entry.RealPath && sz == entry.Size && mod == entry.ModNano
}

func logosResolveDriverIdentity(linker string) (prog string, size, modNano int64, ok bool) {
	prog = linker
	if !filepath.IsAbs(prog) {
		lp, err := exec.LookPath(prog)
		if err != nil {
			return "", 0, 0, false
		}
		prog = lp
	}
	if resolved, err := filepath.EvalSymlinks(prog); err == nil {
		prog = resolved
	}
	st, err := os.Stat(prog)
	if err != nil || !st.Mode().IsRegular() {
		return "", 0, 0, false
	}
	return filepath.Clean(prog), st.Size(), st.ModTime().UnixNano(), true
}

func logosProbeCacheKey(driverReal string, driverSize, driverModNano int64, probeFlags, routingArgs []string) string {
	h := sha256.New()
	tok := func(s string) {
		h.Write([]byte(s))
		h.Write([]byte{0})
	}
	tok(logosProbeCacheVersion)
	tok(driverReal)
	tok(strconv.FormatInt(driverSize, 10))
	tok(strconv.FormatInt(driverModNano, 10))
	for _, f := range probeFlags {
		tok(f)
	}
	tok("--routing--")
	for _, r := range routingArgs {
		tok(r)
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

func logosWriteProbeCache(cacheDir, cacheKey string, entry logosProbeCacheEntry) {
	if cacheDir == "" || cacheKey == "" || entry.LinkerPath == "" || entry.RealPath == "" {
		return
	}
	raw, err := json.Marshal(entry)
	if err != nil {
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
	if _, err := tmp.Write(raw); err != nil {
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

func logosFlagRejectionTokens(flag string) []string {
	low := strings.ToLower(strings.TrimSpace(flag))
	if low == "" {
		return nil
	}
	var toks []string
	add := func(s string) {
		s = strings.TrimSpace(s)
		if len(s) >= 3 {
			toks = append(toks, s)
		}
	}
	add(low)
	inner := strings.TrimPrefix(low, "-wl,")
	add(inner)
	for _, part := range strings.FieldsFunc(inner, func(r rune) bool { return r == ',' || r == '=' }) {
		add(part)
		add(strings.TrimLeft(part, "-"))
	}
	return toks
}

func logosIsConfirmedFlagRejection(flag string, out []byte, state *os.ProcessState) bool {
	if state == nil || !state.Exited() {
		return false
	}
	msg := strings.ToLower(string(out))
	if strings.TrimSpace(msg) == "" {
		return false
	}
	for _, transient := range []string{
		"no space left",
		"disk quota",
		"read-only file system",
		"permission denied",
		"resource temporarily unavailable",
		"cannot allocate memory",
		"out of memory",
		"input/output error",
		"too many open files",
		"file table overflow",
		"text file busy",
		"interrupted system call",
		"broken pipe",
		"segmentation fault",
		"bus error",
		"internal compiler error",
		"cannot create temp",
		"cannot create temporary",
		"unable to make temporary",
		"cannot open output file",
		"error writing",
	} {
		if strings.Contains(msg, transient) {
			return false
		}
	}

	if strings.HasPrefix(flag, "@") {
		lowFlag := strings.ToLower(flag)
		if strings.Contains(msg, lowFlag) &&
			(strings.Contains(msg, "no such file") || strings.Contains(msg, "cannot find") || strings.Contains(msg, "cannot open")) {
			return true
		}
	}

	matchedPhrase := false
	for _, phrase := range []string{
		"unrecognized command-line option",
		"unrecognized command line option",
		"unrecognized option",
		"unrecognized argument",
		"unrecognized -",
		"unknown argument",
		"unknown option",
		"unknown warning option",
		"unknown command-line",
		"unknown -z ",
		"unknown target cpu",
		"unsupported option",
		"unsupported argument",
		"illegal option",
		"invalid option",
		"invalid argument",
		"invalid linker name in argument",
		"argument unused during compilation",
	} {
		if strings.Contains(msg, phrase) {
			matchedPhrase = true
			break
		}
	}
	if !matchedPhrase && strings.Contains(msg, "bad value ") &&
		(strings.Contains(msg, " switch") || strings.Contains(msg, "for '-m") || strings.Contains(msg, "for \"-m")) {
		matchedPhrase = true
	}
	if !matchedPhrase {
		return false
	}

	for _, tok := range logosFlagRejectionTokens(flag) {
		if strings.Contains(msg, tok) {
			return true
		}
	}
	// If the diagnostic quotes a specific option name, require it to have matched
	// one of the probed flag's tokens above so an unrelated bad flag in
	// flagExtldflags cannot poison negative caching of a valid flag.
	if strings.ContainsAny(msg, "'\"`\u2018\u2019\u201c\u201d") {
		return false
	}
	return true
}

func logosEnsureTrivialC(trivialPath string) bool {
	if st, err := os.Stat(trivialPath); err == nil && st.Mode().IsRegular() && st.Size() > 0 {
		return true
	}
	if err := os.WriteFile(trivialPath, []byte("int main() { return 0; }"), 0o666); err != nil {
		Errorf("WriteFile trivial.c failed: %v", err)
		return false
	}
	return true
}

func logosLinkerFlagSupported(arch *sys.Arch, linker, altLinker, flag string) bool {
	archArgs := hostlinkArchArgs(arch)
	untrimmedExtra := append(append([]string(nil), ldflag...), flagExtldflags...)
	flags := append([]string(nil), archArgs...)
	flags = append(flags, trimLinkerArgv(untrimmedExtra)...)
	if altLinker != "" {
		flags = append(flags, "-fuse-ld="+altLinker)
	}

	normFlag := logosNormalizeProbeFlag(flag)
	rawRoutingInput := make([]string, 0, len(archArgs)+len(untrimmedExtra)+2)
	rawRoutingInput = append(rawRoutingInput, archArgs...)
	rawRoutingInput = append(rawRoutingInput, untrimmedExtra...)
	if altLinker != "" {
		rawRoutingInput = append(rawRoutingInput, "-fuse-ld="+altLinker)
	}
	rawRoutingInput = append(rawRoutingInput, normFlag)
	routing := logosExtractLinkerRouting(rawRoutingInput)

	keyFlags := append(append([]string(nil), flags...), normFlag)
	cacheDir := logosProbeCacheDir()
	cacheKey := ""
	driverReal, driverSize, driverMod, driverOK := logosResolveDriverIdentity(linker)
	if cacheDir != "" && driverOK {
		cacheKey = logosProbeCacheKey(driverReal, driverSize, driverMod, keyFlags, routing.routingArgs)
		if cacheKey != "" {
			if raw, err := os.ReadFile(filepath.Join(cacheDir, cacheKey)); err == nil {
				var entry logosProbeCacheEntry
				if json.Unmarshal(raw, &entry) == nil && logosValidateProbeCacheEntry(entry, routing.bDirs) {
					return entry.Supported
				}
			}
		}
	}

	trivialPath := filepath.Join(*flagTmpdir, "trivial.c")
	if !logosEnsureTrivialC(trivialPath) {
		return false
	}

	seq := logosProbeSeq.Add(1)
	outPath := filepath.Join(*flagTmpdir, "probe-"+strconv.FormatUint(seq, 10)+".out")
	defer os.Remove(outPath)

	runFlags := append(flags, "-o", outPath, flag, trivialPath)
	cmd := exec.Command(linker, runFlags...)
	cmd.Env = append([]string{"LC_ALL=C"}, os.Environ()...)
	out, err := cmd.CombinedOutput()
	supported := err == nil && !bytes.Contains(out, []byte("unrecognized")) && !bytes.Contains(out, []byte("unknown"))
	if cacheDir != "" && cacheKey != "" && driverOK {
		if supported {
			if entry, ok := logosEstablishUnderlyingLinker(linker, driverReal, driverSize, driverMod, routing); ok {
				entry.Supported = true
				logosWriteProbeCache(cacheDir, cacheKey, entry)
			}
		} else if logosIsConfirmedFlagRejection(flag, out, cmd.ProcessState) {
			if entry, ok := logosEstablishUnderlyingLinker(linker, driverReal, driverSize, driverMod, routing); ok {
				entry.Supported = false
				logosWriteProbeCache(cacheDir, cacheKey, entry)
			}
		}
	}
	return supported
}
