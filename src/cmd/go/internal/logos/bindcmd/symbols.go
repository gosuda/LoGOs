// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package bindcmd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"cmd/go/internal/gover"
	"cmd/internal/logos/ejectpath"
	"cmd/internal/quoted"

	"golang.org/x/mod/modfile"
)

// androidSymbolsZipPath returns the path where unstripped Android shared
// libraries (<abi>/lib<name>.so) are archived for Play Console / NDK crash
// symbolication.
func (p *preparedPlan) androidSymbolsZipPath() string {
	if p == nil || p.cfg == nil {
		return ""
	}
	if p.cfg.symbolsDir != "" {
		return filepath.Join(p.cfg.symbolsDir, "native-debug-symbols.zip")
	}
	if p.cfg.output == "" {
		return ""
	}
	ext := filepath.Ext(p.cfg.output)
	stem := strings.TrimSuffix(p.cfg.output, ext)
	return stem + "-native-debug-symbols.zip"
}

func (p *preparedPlan) writeAndroidDebugSymbols(zipPath string, unstripped map[string]string) error {
	if zipPath == "" || len(unstripped) == 0 {
		return nil
	}
	entries := make(map[string]string, len(unstripped))
	for abi, lib := range unstripped {
		entries[abi+"/"+filepath.Base(lib)] = lib
	}
	return writeZipArchive(zipPath, entries)
}

func (p *preparedPlan) writeIOSSymbols(unstripped map[string]string) error {
	if p == nil || p.cfg == nil || p.cfg.symbolsDir == "" || len(unstripped) == 0 {
		return nil
	}
	for sliceName, archivePath := range unstripped {
		data, err := os.ReadFile(archivePath)
		if err != nil {
			return err
		}
		dst := filepath.Join(p.cfg.symbolsDir, sliceName, filepath.Base(archivePath))
		if err := writeFile(dst, data); err != nil {
			return err
		}
	}
	return nil
}

// stripAndroidSharedLibrary writes a stripped copy of srcPath to dstPath when
// an LLVM or GNU strip tool capable of handling the target ELF is available,
// falling back to an unmodified copy when no compatible strip binary exists on
// the cross-compilation host.
func stripAndroidSharedLibrary(ctx context.Context, env []string, srcPath, dstPath string) error {
	data, err := os.ReadFile(srcPath)
	if err != nil {
		return err
	}
	if err := writeFile(dstPath, data); err != nil {
		return err
	}
	stripTool := discoverStripBinary(ctx, env)
	if stripTool == "" {
		return nil
	}
	tmpPath := dstPath + ".strip"
	if err := writeFile(tmpPath, data); err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmpPath) }()

	cmd := exec.CommandContext(ctx, stripTool, "--strip-unneeded", tmpPath)
	if err := cmd.Run(); err != nil {
		return nil
	}
	if err := checkELFAlignment(tmpPath); err != nil {
		return nil
	}
	return os.Rename(tmpPath, dstPath)
}

func discoverStripBinary(ctx context.Context, env []string) string {
	if rawCC := lookupEnv(env, "CC"); rawCC != "" {
		if parts, err := quoted.Split(rawCC); err == nil && len(parts) > 0 {
			ccDir := filepath.Dir(parts[0])
			for _, candidate := range []string{"llvm-strip", "strip"} {
				full := filepath.Join(ccDir, candidate)
				if runtime.GOOS == "windows" {
					full += ".exe"
				}
				if info, err := os.Stat(full); err == nil && !info.IsDir() {
					return full
				}
			}
			out, err := exec.CommandContext(ctx, parts[0], append(parts[1:], "--print-prog-name=llvm-strip")...).Output()
			if err == nil {
				prog := strings.TrimSpace(string(out))
				if prog != "" && prog != "llvm-strip" {
					if info, statErr := os.Stat(prog); statErr == nil && !info.IsDir() {
						return prog
					}
				}
			}
		}
	}
	if path, err := exec.LookPath("llvm-strip"); err == nil {
		return path
	}
	return ""
}

// emitPureGoWorkspace runs `logos eject -o emitDir` to materialize a pure-Go
// copy of the bound main module and writes the pure-Go FFI bridge plus host
// Swift/Kotlin bindings into `emitDir/_logos_bind` so upstream Go 1.27+ can
// compile the mobile library directly without LoGOs.
func (p *preparedPlan) emitPureGoWorkspace(ctx context.Context, emitDir string) error {
	hostSlice := sliceSpec{name: "host", goos: runtime.GOOS, goarch: runtime.GOARCH}
	ejectCmd, err := toolchain(ctx, hostSlice, "eject", "-o", emitDir)
	if err != nil {
		return err
	}
	var stderr bytes.Buffer
	ejectCmd.Stdout = &stderr
	ejectCmd.Stderr = &stderr
	if err := ejectCmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return fmt.Errorf("ejecting main module to %s: %s", emitDir, msg)
		}
		return fmt.Errorf("ejecting main module to %s: %w", emitDir, err)
	}

	bindDir := filepath.Join(emitDir, "_logos_bind")
	ejectedBridge := rewriteBridgeForEjectedRT(p.bridge)
	bridgeMod, err := buildEjectedBridgeGoMod(emitDir, p.modulePath, ejectedBridge)
	if err != nil {
		return err
	}

	err = errors.Join(
		writeFile(filepath.Join(bindDir, ".logos-bind-owned"), []byte("// "+logosGeneratedMarker+"\n")),
		writeFile(filepath.Join(bindDir, "go.mod"), bridgeMod),
		writeFile(filepath.Join(bindDir, "bridge.go"), ejectedBridge),
	)
	if err != nil {
		return err
	}

	switch p.cfg.target {
	case targetAndroid:
		return errors.Join(
			writeFile(filepath.Join(bindDir, "jni.c"), p.jniShim),
			writeFile(filepath.Join(bindDir, p.kotlinRelPath()), p.kotlin),
		)
	case targetIOS:
		errs := []error{
			writeFile(filepath.Join(bindDir, "Headers", p.cModule+".h"), p.cHeader),
			writeFile(filepath.Join(bindDir, "Headers", "module.modulemap"), generateModuleMap(p.cModule)),
			writeFile(filepath.Join(bindDir, "Sources", p.swiftMod, "Bindings.swift"), p.swift),
		}
		if p.iosPrivacyEnabled() {
			errs = append(errs, writeFile(filepath.Join(bindDir, "Sources", p.swiftMod, "PrivacyInfo.xcprivacy"), generatePrivacyManifest(p.privacyReasons)))
		}
		return errors.Join(errs...)
	default:
		return nil
	}
}

func rewriteBridgeForEjectedRT(bridge []byte) []byte {
	return bytes.ReplaceAll(bridge, []byte(`"logos/rt"`), []byte(`"`+ejectpath.SupportModule+`"`))
}

func buildEjectedBridgeGoMod(ejectedRoot, boundPkgPath string, ejectedBridge []byte) ([]byte, error) {
	rootModPath := filepath.Join(ejectedRoot, "go.mod")
	rawMod, err := os.ReadFile(rootModPath)
	if err != nil {
		return nil, err
	}
	parsed, err := modfile.Parse(rootModPath, rawMod, nil)
	if err != nil {
		return nil, err
	}
	if parsed.Module == nil || parsed.Module.Mod.Path == "" {
		return nil, errors.New("ejected go.mod has no module declaration")
	}
	mainModPath := parsed.Module.Mod.Path
	goVer := gover.Local()
	if parsed.Go != nil && parsed.Go.Version != "" {
		goVer = parsed.Go.Version
	}
	reqVer := placeholderModuleVersion(mainModPath)

	out := new(modfile.File)
	if err := out.AddModuleStmt(boundPkgPath + "/logosbindbridge"); err != nil {
		return nil, err
	}
	if err := out.AddGoStmt(goVer); err != nil {
		return nil, err
	}
	if err := out.AddRequire(mainModPath, reqVer); err != nil {
		return nil, err
	}
	if bytes.Contains(ejectedBridge, []byte(`"`+ejectpath.SupportModule+`"`)) {
		if err := out.AddRequire(ejectpath.SupportModule, "v0.0.0"); err != nil {
			return nil, err
		}
	}
	if err := out.AddReplace(mainModPath, "", "..", ""); err != nil {
		return nil, err
	}

	// Propagate local relative replace directives from the ejected root go.mod
	// (such as _logos_deps/rt and any ejected _logos_deps/* modules), rebasing
	// relative paths by one parent level ("..").
	for _, rep := range parsed.Replace {
		newPath := rep.New.Path
		if rep.New.Version == "" && newPath != "" && !filepath.IsAbs(newPath) {
			newPath = filepath.ToSlash(filepath.Join("..", newPath))
			if !strings.HasPrefix(newPath, ".") {
				newPath = "./" + newPath
			}
		}
		if err := out.AddReplace(rep.Old.Path, rep.Old.Version, newPath, rep.New.Version); err != nil {
			return nil, err
		}
	}
	out.Cleanup()
	return out.Format()
}

func placeholderModuleVersion(modPath string) string {
	idx := strings.LastIndexByte(modPath, '/')
	if idx <= 0 {
		return "v0.0.0"
	}
	last := modPath[idx+1:]
	if len(last) >= 2 && last[0] == 'v' && last[1] >= '2' && last[1] <= '9' {
		allDigits := true
		for i := 1; i < len(last); i++ {
			if last[i] < '0' || last[i] > '9' {
				allDigits = false
				break
			}
		}
		if allDigits {
			return last + ".0.0"
		}
	}
	return "v0.0.0"
}
