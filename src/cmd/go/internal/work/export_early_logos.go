// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package work

import (
	"context"
	"fmt"
	"internal/godebug"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strings"
	"time"

	"cmd/go/internal/base"
	"cmd/go/internal/cache"
	"cmd/go/internal/cfg"
	"cmd/go/internal/str"
)

var goexportoverlap = godebug.New("#goexportoverlap")

func useEarlySymIdx() bool {
	return goexportoverlap.Value() == "1"
}

func (b *Builder) canOverlapCompiles() bool {
	if goexportoverlap.Value() != "1" || openExportPipe == nil || cfg.CmdName != "build" || cfg.BuildToolchainName != "gc" ||
		cfg.GOCACHEPROG != "" || cfg.BuildP < 2 || cfg.BuildN || cfg.BuildCover || cfg.BuildLinkshared || len(cfg.BuildToolexec) != 0 ||
		cfg.Logos || b.VetLogos || b.IsCmdList || b.NeedExport || b.NeedCompiledGoFiles || b.AllowErrors ||
		cfg.DebugActiongraph != "" || strings.Contains(os.Args[0], "go_bootstrap") {
		return false
	}
	switch cfg.BuildBuildmode {
	case "default", "exe", "archive":
		return true
	}
	return false
}

func canUseEarlyExports(a *Action) bool {
	if _, ok := a.Actor.(*buildActor); !ok || !a.needBuild || a.needVet || !a.noSynthOwners {
		return false
	}
	p := a.Package
	if p == nil {
		return false
	}
	return p.Error == nil && !p.BinaryOnly && p.ImportPath != logosRuntimePkg &&
		!p.IsLogos() && !p.Internal.LogosEject && !p.Internal.LogosNext && !p.UsesCgo() && !p.UsesSwig() && p.Internal.Cover.Mode == "" &&
		!p.Internal.Cover.GenMeta && !p.Internal.FuzzInstrument && p.Internal.PGOProfile == "" &&
		len(p.Internal.Gcflags) == 0 && len(p.GoFiles) != 0 &&
		len(p.CFiles)+len(p.CXXFiles)+len(p.MFiles)+len(p.FFiles)+len(p.HFiles)+len(p.SFiles)+len(p.SysoFiles) == 0
}

func (a *Action) enableEarlyCompile(ctx context.Context) {
	if a.early == nil {
		ctx, cancel := context.WithCancel(ctx)
		a.early = &earlyCompile{ctx: ctx, cancel: cancel}
	}
}

func (a *Action) bindExportViews(ctx context.Context, i int) {
	check := a.Deps[i]
	imports := check.Deps
	for j, dep := range imports {
		if !canUseEarlyExports(dep) {
			continue
		}
		dep.enableEarlyCompile(ctx)
		a.enableEarlyCompile(ctx)
		if dep.early.view == nil {
			dep.early.view = &Action{Mode: "build-export", Package: dep.Package}
		}
		if a.early.deps == nil {
			a.early.deps = slices.Clone(a.Deps[:i+1])
			check.Deps = a.early.deps[:i]
		}
		check.Deps[j] = dep.early.view
	}
}

func prepareEarlyCompiles(ctx context.Context, all []*Action) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	base.StartSigHandlers()
	terminated := make(chan os.Signal, 1)
	notifyTermination(terminated)
	go func() {
		defer close(done)
		select {
		case <-base.Interrupted:
		case <-terminated:
		case <-ctx.Done():
		}
		cancel()
	}()
	for _, a := range all {
		if !canUseEarlyExports(a) {
			continue
		}
		for i, check := range a.Deps {
			if check.Mode == "build check cache" {
				a.bindExportViews(ctx, i)
				break
			}
		}
	}
	return ctx, func() {
		cancel()
		<-done
		signal.Stop(terminated)
	}
}

func (sh *Shell) command(path string, args ...string) *exec.Cmd {
	if sh.buildCtx == nil {
		return exec.Command(path, args...)
	}
	cmd := exec.CommandContext(sh.buildCtx, path, args...)
	cancelProcessGroup(cmd)
	return cmd
}

func (b *Builder) releaseExport(view *Action, file, exportID string, failed *Action) {
	view.built, view.exportID = file, exportID
	for _, check := range view.triggers {
		if failed != nil {
			check.Failed = failed
		}
		if check.pending--; check.pending == 0 {
			b.ready.push(check)
			b.readySema <- true
		}
	}
}

func (b *Builder) completeExport(a *Action) {
	if a.early == nil {
		return
	}
	view := a.early.view
	if view != nil && view.built == "" {
		view.buildID = a.buildID
		b.releaseExport(view, a.built, a.exportID, a.Failed)
	}
	if a.Failed == nil {
		return
	}
	for _, t := range a.triggers {
		if t.early != nil {
			t.early.cancel()
		}
	}
}

func (b *Builder) finishEarlyCompile(a *Action) error {
	defer func() { a.inputSnapshot = nil }()
	e := a.early
	if err := e.ctx.Err(); err != nil {
		return err
	}
	defer b.flushOutput(a)
	if e.err != nil {
		return e.err
	}
	if a.built != "" {
		if e.replay {
			showStdout(b, cache.Default(), a, "stdout")
		}
		return nil
	}
	objpkg := a.Objdir + "_pkg_.a"
	if err := b.updateBuildID(a, objpkg); err != nil {
		return err
	}
	cache.PutBytes(cache.Default(), cache.Subkey(a.actionID, "stdout"), a.output)
	b.cacheSrcFiles(a, a.Package.GoFiles)
	a.built = objpkg
	return nil
}

var openExportPipe func(string) (*os.File, *os.File, error)

func (b *Builder) watchExport(a *Action, path string) func() {
	r, w, err := openExportPipe(a.Objdir + "export.fifo")
	if err != nil {
		return nil
	}
	done := make(chan struct{})
	buildID := a.buildID
	go func() {
		defer close(done)
		var ready [1]byte
		if _, err := io.ReadFull(r, ready[:]); err != nil || ready[0] != '\n' {
			return
		}
		id, ok := readArchiveExportID(path)
		if !ok {
			return
		}
		b.exec.Lock()
		if a.early.ctx.Err() == nil {
			if view := a.early.view; view != nil && view.built == "" {
				view.buildID = buildID
				b.releaseExport(view, path, id, nil)
			}
		}
		b.exec.Unlock()
	}()
	return func() {
		w.Write([]byte{0})
		w.Close()
		<-done
		r.Close()
		os.Remove(r.Name())
	}
}

func (sh *Shell) runEarlyCompiler(a *Action, args []any) ([]byte, error) {
	argv := str.StringList(args...)
	for _, arg := range argv {
		if strings.HasPrefix(arg, "@") {
			return nil, fmt.Errorf("invalid command-line argument %s in command: %s", arg, joinUnambiguously(argv))
		}
	}
	if cfg.BuildX {
		sh.ShowCmd(base.Cwd(), "%s", joinUnambiguously(str.StringList(cfgChangedEnv, argv)))
	}
	cmd := exec.CommandContext(a.early.ctx, argv[0], argv[1:]...)
	cancelProcessGroup(cmd)
	cmd.Dir = base.Cwd()
	cmd.Env = append(cmd.Environ(), "TOOLEXEC_IMPORTPATH="+a.Package.Desc())
	cmd.Env = append(cmd.Env, cfgChangedEnv...)
	cleanup := passLongArgsInResponseFiles(cmd)
	defer cleanup()
	start := time.Now()
	out, err := cmd.CombinedOutput()
	if a.json != nil {
		aj := a.json
		aj.Cmd = append(aj.Cmd, joinUnambiguously(argv))
		aj.CmdReal += time.Since(start)
		if ps := cmd.ProcessState; ps != nil {
			aj.CmdUser += ps.UserTime()
			aj.CmdSys += ps.SystemTime()
		}
	}
	if err != nil {
		return out, fmt.Errorf("%s: %w", argv[0], err)
	}
	return out, nil
}

func joinCompilerArchives(archive, export, object string) error {
	x, err := os.Open(export)
	if err != nil {
		return err
	}
	defer x.Close()
	o, err := os.Open(object)
	if err != nil {
		return err
	}
	defer o.Close()
	var magic [len(arMagic)]byte
	if _, err := io.ReadFull(o, magic[:]); err != nil || string(magic[:]) != arMagic {
		return fmt.Errorf("invalid compiler object archive %s", object)
	}
	info, err := o.Stat()
	if err != nil {
		return err
	}
	size := info.Size() - int64(len(magic))
	name, n, ok := readArchiveMemberHeader(o, size)
	if !ok || name != "_go_.o" || n == 0 || arHeaderSize+n+n%2 != size {
		return fmt.Errorf("invalid compiler object member in %s", object)
	}
	dst, err := os.OpenFile(archive, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0666)
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, io.MultiReader(x, io.NewSectionReader(o, int64(len(magic)), size)))
	if closeErr := dst.Close(); err == nil {
		err = closeErr
	}
	return err
}
