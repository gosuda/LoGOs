// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build darwin || dragonfly || freebsd || illumos || linux || netbsd || openbsd || windows

package work

import (
	"context"
	"errors"
	"fmt"
	"go/build"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"cmd/go/internal/base"
	"cmd/go/internal/cache"
	"cmd/go/internal/cfg"
	"cmd/go/internal/fsys"
	"cmd/go/internal/load"
	"cmd/internal/buildid"
)

func init() {
	coalesceArchive = coalesceColdArchive
}

var (
	checkVerifyMode sync.Once
	verifyMode      bool
)

func localArchiveCache(b *Builder, a *Action) *cache.DiskCache {
	if cfg.BuildA || cfg.BuildN || cfg.BuildToolchainName != "gc" || b.IsCmdList || b.NeedExport || b.NeedCompiledGoFiles || logosNoCacheReason(a) != "" {
		return nil
	}
	if !ordinaryArchive(a) {
		return nil
	}
	dc, ok := cache.Default().(*cache.DiskCache)
	if !ok {
		return nil
	}
	checkVerifyMode.Do(func() {
		_, err := dc.Get(a.actionID)
		verifyMode = errors.Is(err, cache.ErrVerifyMode)
	})
	if verifyMode {
		return nil
	}
	return dc
}

func ordinaryArchive(a *Action) bool {
	p := a.Package
	return a.Mode == "build" && !a.needVet && a.inputSnapshot != nil && !p.UsesCgo() && !p.UsesSwig() &&
		p.Internal.Cover.Mode == "" && len(p.Internal.Gcflags) == 0 && os.Getenv("GOSSAFUNC") == "" && os.Getenv("GOCOMPILEDEBUG") == ""
}

const archiveElectionLimit = 30 * time.Second

func coalesceColdArchive(ctx context.Context, b *Builder, a, check *Action) (release func(), hit bool, err error) {
	dc := localArchiveCache(b, a)
	if dc == nil {
		return nil, false, nil
	}
	dir, _, err := cache.DefaultDir()
	if err != nil {
		return nil, false, err
	}
	id := a.actionID
	deadline := time.Now().Add(archiveElectionLimit)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	backoff := time.Millisecond
	for {
		release, err = lockArchive(ctx, dir, id, deadline)
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				return nil, false, nil
			}
			if errors.Is(err, context.Canceled) {
				return nil, false, err
			}
			return nil, false, nil
		}
		fresh, err := b.refreshArchiveInputs(check, a, id)
		if err != nil {
			return release, false, err
		}
		if fresh == id {
			hit, err = b.recheckArchive(dc, a, id)
			if err != nil {
				return release, hit, err
			}
			if hit {
				if release != nil {
					release()
				}
				return nil, true, nil
			}
			if release != nil {
				return release, false, nil
			}
			// Cache is still cold and we do not own the lock; back off and retry until the deadline.
			if !time.Now().Before(deadline) {
				return nil, false, nil
			}
			delay := backoff + rand.N(backoff)
			backoff = min(2*backoff, 20*time.Millisecond)
			delay = min(delay, time.Until(deadline))
			if delay <= 0 {
				return nil, false, nil
			}
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				if errors.Is(ctx.Err(), context.DeadlineExceeded) {
					return nil, false, nil
				}
				return nil, false, ctx.Err()
			case <-base.Interrupted:
				timer.Stop()
				return nil, false, context.Canceled
			case <-timer.C:
			}
			continue
		}
		if id != a.actionID {
			return release, false, fmt.Errorf("input changed during build: %s", a.Package.ImportPath)
		}
		if release != nil {
			release()
			release = nil
		}
		id = fresh
	}
}

func (b *Builder) refreshArchiveInputs(check, a *Action, id cache.ActionID) (cache.ActionID, error) {
	var readErr error
	fresh, synth, files, _, _, pkgErr := b.buildActionIDWithHash(check, func(path string) string {
		sum, err := cache.ReadFileHash(fsys.Actual(path))
		if err != nil {
			readErr = fmt.Errorf("input changed during build: %s: %w", path, err)
			return ""
		}
		return buildid.HashToString(sum)
	})
	if pkgErr != nil {
		return fresh, pkgErr
	}
	if readErr != nil || fresh != id || fresh == a.actionID {
		return fresh, readErr
	}
	if err := verifyFreshArchiveMetadata(a.Package); err != nil {
		return fresh, err
	}
	candidate := &inputSnapshot{files: files}
	if err := candidate.captureFileInfo(); err != nil {
		return fresh, err
	}
	prev := a.inputSnapshot
	a.inputSnapshot = candidate
	if file := changedInput(a); file != "" {
		a.inputSnapshot = prev
		return fresh, fmt.Errorf("input changed during build: %s", file)
	}
	check.Provider.(*checkCacheProvider).synth = synth
	return fresh, nil
}

func verifyFreshArchiveMetadata(p *load.Package) error {
	source := p
	var test *load.TestArchive
	if p.ForTest != "" {
		test = p.TestArchive()
		if test != nil {
			source = test.Source
		} else if p.ImportPath == p.ForTest || p.ImportPath == p.ForTest+"_test" {
			return fmt.Errorf("input changed during build: %s", p.ImportPath)
		}
	}
	fresh, err := freshArchiveBuild(source)
	if err != nil {
		return fmt.Errorf("input changed during build: %s: %w", p.ImportPath, err)
	}
	orig := p.Internal.Build
	if test != nil {
		if err := test.CheckDiscovery(fresh); err != nil {
			return fmt.Errorf("input changed during build: %s: %w", p.ImportPath, err)
		}
		if p.ImportPath == source.ImportPath {
			if !slices.Equal(test.TestImports, fresh.TestImports) ||
				!slices.Equal(orig.TestEmbedPatterns, fresh.TestEmbedPatterns) {
				return fmt.Errorf("input changed during build: %s", p.ImportPath)
			}
			fresh.Directives = append(slices.Clip(fresh.Directives), fresh.TestDirectives...)
		} else {
			orig = &build.Package{
				Name: p.Name, GoFiles: p.GoFiles, Imports: test.XTestImports,
				Directives: orig.Directives, EmbedPatterns: source.XTestEmbedPatterns,
			}
			fresh = &build.Package{
				Name: fresh.Name + "_test", GoFiles: fresh.XTestGoFiles, Imports: fresh.XTestImports,
				Directives: fresh.XTestDirectives, EmbedPatterns: fresh.XTestEmbedPatterns,
			}
		}
	}
	if orig == nil || orig.Name != fresh.Name || orig.BinaryOnly != fresh.BinaryOnly ||
		!slices.EqualFunc(orig.Directives, fresh.Directives, func(a, b build.Directive) bool {
			return a.Text == b.Text
		}) {
		return fmt.Errorf("input changed during build: %s", p.ImportPath)
	}
	for _, field := range [...]struct{ loaded, current []string }{
		{orig.Imports, fresh.Imports},
		{orig.GoFiles, fresh.GoFiles},
		{orig.CgoFiles, fresh.CgoFiles},
		{orig.CFiles, fresh.CFiles},
		{orig.CXXFiles, fresh.CXXFiles},
		{orig.MFiles, fresh.MFiles},
		{orig.HFiles, fresh.HFiles},
		{orig.FFiles, fresh.FFiles},
		{orig.SFiles, fresh.SFiles},
		{orig.SwigFiles, fresh.SwigFiles},
		{orig.SwigCXXFiles, fresh.SwigCXXFiles},
		{orig.SysoFiles, fresh.SysoFiles},
		{orig.CgoCFLAGS, fresh.CgoCFLAGS},
		{orig.CgoCPPFLAGS, fresh.CgoCPPFLAGS},
		{orig.CgoCXXFLAGS, fresh.CgoCXXFLAGS},
		{orig.CgoFFLAGS, fresh.CgoFFLAGS},
		{orig.CgoLDFLAGS, fresh.CgoLDFLAGS},
		{orig.CgoPkgConfig, fresh.CgoPkgConfig},
		{orig.EmbedPatterns, fresh.EmbedPatterns},
	} {
		if !slices.Equal(field.loaded, field.current) {
			return fmt.Errorf("input changed during build: %s", p.ImportPath)
		}
	}
	patterns := fresh.EmbedPatterns
	if test != nil && p.ImportPath == source.ImportPath {
		patterns = append(slices.Clip(patterns), fresh.TestEmbedPatterns...)
	}
	for _, pattern := range patterns {
		files, err := load.ResolveEmbed(p.Dir, []string{pattern})
		if err != nil {
			return fmt.Errorf("input changed during build: %s: %w", p.ImportPath, err)
		}
		if !slices.Equal(files, p.Internal.Embed[pattern]) {
			return fmt.Errorf("input changed during build: %s", p.ImportPath)
		}
	}
	return nil
}

func (b *Builder) recheckArchive(dc *cache.DiskCache, a *Action, id cache.ActionID) (bool, error) {
	if id == a.actionID {
		if _, err := dc.Get(id); err != nil {
			return false, nil
		}
	}
	rekeyed := id != a.actionID
	hit := b.useCache(a, id, "", !b.quietVetCompile(a))
	if !hit && !rekeyed {
		return false, nil
	}
	if file := changedInput(a); file != "" {
		return false, fmt.Errorf("input changed during build: %s", file)
	}
	return hit, nil
}

func lockArchive(ctx context.Context, dir string, id cache.ActionID, deadline time.Time) (func(), error) {
	name := filepath.Join(dir, fmt.Sprintf("%02x", id[0]), fmt.Sprintf("build-%x-a", id))
	backoff := time.Millisecond
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-base.Interrupted:
			return nil, context.Canceled
		default:
		}
		if err := os.MkdirAll(filepath.Dir(name), 0o777); err != nil {
			return nil, err
		}
		f, err := openArchiveClaim(name)
		if err != nil {
			if !isArchiveClaimTransient(err) {
				return nil, err
			}
			ok, waitErr := backoffArchiveClaim(ctx, deadline, &backoff)
			if !ok {
				return nil, waitErr
			}
			continue
		}
		owned, err := waitArchiveLock(ctx, f, deadline)
		if !owned {
			_ = f.Close()
			return nil, err
		}
		held, err1 := f.Stat()
		if err1 != nil {
			unlockArchive(f)
			_ = f.Close()
			return nil, err1
		}
		current, err2 := statArchiveClaim(name)
		if err2 != nil && !isArchiveClaimGone(err2) {
			unlockArchive(f)
			_ = f.Close()
			return nil, err2
		}
		if err2 != nil || !os.SameFile(held, current) {
			// Stale inode: unlock, close, and reopen the claim path after backing off.
			unlockArchive(f)
			_ = f.Close()
			ok, waitErr := backoffArchiveClaim(ctx, deadline, &backoff)
			if !ok {
				return nil, waitErr
			}
			continue
		}
		return func() {
			_ = removeArchiveClaim(name)
			unlockArchive(f)
			_ = f.Close()
		}, nil
	}
}

func backoffArchiveClaim(ctx context.Context, deadline time.Time, backoff *time.Duration) (bool, error) {
	delay := *backoff + rand.N(*backoff)
	*backoff = min(2*(*backoff), 20*time.Millisecond)
	remaining := time.Until(deadline)
	if remaining <= 0 {
		return false, nil
	}
	delay = min(delay, remaining)
	timer := time.NewTimer(delay)
	select {
	case <-ctx.Done():
		timer.Stop()
		return false, ctx.Err()
	case <-base.Interrupted:
		timer.Stop()
		return false, context.Canceled
	case <-timer.C:
		return true, nil
	}
}

func waitArchiveLock(ctx context.Context, f *os.File, deadline time.Time) (bool, error) {
	var timer *time.Timer
	for backoff := time.Millisecond; ; backoff = min(2*backoff, 20*time.Millisecond) {
		locked, err := tryLockArchive(f)
		if err != nil {
			return false, err
		}
		if locked {
			return true, nil
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return false, nil
		}
		delay := backoff + rand.N(backoff)
		if delay > remaining {
			delay = remaining
		}
		if timer == nil {
			timer = time.NewTimer(delay)
		} else {
			timer.Reset(delay)
		}
		select {
		case <-ctx.Done():
			timer.Stop()
			return false, ctx.Err()
		case <-base.Interrupted:
			timer.Stop()
			return false, context.Canceled
		case <-timer.C:
		}
	}
}
