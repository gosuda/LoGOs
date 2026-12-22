// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package work

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"

	"cmd/go/internal/base"
	"cmd/go/internal/cfg"
	"cmd/go/internal/load"
	"cmd/go/internal/logos/capabilities"
	"cmd/go/internal/logos/settings"
	"cmd/go/internal/modload"
	"golang.org/x/mod/module"
)

var errLogosConflictingLinkPolicy = errors.New("logos: conflicting workspace capability policies for shared output")

func logosSharedLinkOwners(topLevel []*Action) []*load.Package {
	seen := make(map[string]bool)
	var owners []*load.Package
	for _, dep := range topLevel {
		if dep == nil {
			continue
		}
		p := dep.Package
		if p == nil || p.Standard {
			continue
		}
		if !(p.Module != nil && p.Module.Main) && !p.Internal.CmdlineFiles {
			continue
		}
		key := "dir:" + p.Dir
		if p.Module != nil {
			key = "mod:" + p.Module.Path
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		owners = append(owners, p)
	}
	if len(owners) == 0 {
		return []*load.Package{nil}
	}
	return owners
}

func logosSnapshotLinkPolicy(ld *modload.Loader, a *Action) error {
	if !cfg.Logos {
		return nil
	}
	owners := []*load.Package{a.Package}
	if a.Mode == "go build -buildmode=shared" {
		owners = logosSharedLinkOwners(a.Deps[0].Deps)
	}
	var snapshot []byte
	for _, owner := range owners {
		cf, mains, err := load.MainModuleLinkPolicy(ld, owner)
		if err != nil {
			return err
		}
		policy := capabilities.PolicyForLink(cf, mains)
		if len(owners) > 1 {
			policy.ReflectAllowlist = logosAllowlistSet(policy.ReflectAllowlist)
			policy.TransitiveExecAllowlist = logosAllowlistSet(policy.TransitiveExecAllowlist)
			policy.TransitiveNetAllowlist = logosAllowlistSet(policy.TransitiveNetAllowlist)
		}
		encoded, err := json.Marshal(policy)
		if err != nil {
			return err
		}
		if snapshot == nil {
			snapshot = encoded
		} else if !bytes.Equal(snapshot, encoded) {
			return errLogosConflictingLinkPolicy
		}
	}
	a.logosLinkPolicy = snapshot
	return nil
}

// logosCaptureLinkPolicy snapshots the link policy for a. When the
// Builder allows errors (go list -e), it binds a snapshot failure to
// the link action instead of aborting graph construction, so
// Builder.Do records it on the package when no load error is present
// (only one package per module claims a malformed configuration error)
// and keeps the existing load error otherwise; the listing then emits
// JSON instead of aborting. The compile dependency normally fails
// first on the package load error (checkCacheForBuild returns
// p.Error), so the link is skipped via Failed propagation. The actor
// guards the cache-hit path where compilation succeeds from cache
// before that check: the link must still fail rather than run with a
// missing policy. A conflicting shared policy is fatal. For other
// snapshot failures the actor returns the error when the builder
// allows errors or when this call is the first to claim the module
// configuration error; when load already claimed it, the actor
// returns a silent cmdError so the link fails without printing the
// error twice, unless the link's own package or a tested package
// it imports is the claimer, in which case the actor returns the
// full error because no compile failure will print it on the
// cache-hit path.
func logosCaptureLinkPolicy(b *Builder, ld *modload.Loader, a *Action) {
	if err := logosSnapshotLinkPolicy(ld, a); err != nil {
		if errors.Is(err, errLogosConflictingLinkPolicy) {
			base.Fatal(err)
		}
		allowErrors := b != nil && b.AllowErrors
		claimed := false
		if !allowErrors {
			claimed = logosLinkConfigClaimed(ld, a) && !logosLinkOwnerErrorMatches(a, err)
		}
		a.Actor = ActorFunc(func(_ *Builder, _ context.Context, _ *Action) error {
			if allowErrors || !claimed {
				return err
			}
			e := &cmdError{}
			if a != nil && a.Package != nil {
				e.importPath = a.Package.ImportPath
			}
			return e
		})
	}
}

func logosLinkConfigClaimed(ld *modload.Loader, a *Action) bool {
	p := logosLinkPolicyOwner(a)
	root := ""
	if p != nil && !p.Internal.CmdlineFiles {
		if p.Module != nil {
			if ld != nil && ld.MainModules != nil {
				root = ld.MainModules.ModRoot(module.Version{Path: p.Module.Path, Version: p.Module.Version})
			}
			if root == "" && p.Module.Main {
				root = p.Module.Dir
			}
		}
	}
	return !settings.ModuleAt(root).ClaimError()
}

func logosLinkPolicyOwner(a *Action) *load.Package {
	if a == nil {
		return nil
	}
	if a.Mode == "go build -buildmode=shared" && len(a.Deps) > 0 && a.Deps[0] != nil {
		for _, owner := range logosSharedLinkOwners(a.Deps[0].Deps) {
			if owner != nil {
				return owner
			}
		}
	}
	p := a.Package
	if p != nil && p.Internal.TestmainGo != nil {
		for _, q := range p.Internal.Imports {
			if q != nil && q.ForTest != "" && q.Module != nil {
				return q
			}
		}
	}
	return p
}

func logosLinkOwnerErrorMatches(a *Action, err error) bool {
	matches := func(p *load.Package) bool {
		return p != nil && p.Error != nil && p.Error.Err != nil && (p.Error.Err == err || p.Error.Err.Error() == err.Error())
	}
	if a == nil || err == nil {
		return false
	}
	if matches(a.Package) {
		return true
	}
	if a.Package != nil && a.Package.Internal.TestmainGo != nil {
		for _, q := range a.Package.Internal.Imports {
			if matches(q) {
				return true
			}
		}
	}
	return false
}

func logosAllowlistSet(patterns []string) []string {
	return slices.Compact(slices.Sorted(slices.Values(patterns)))
}

func logosHashLinkPolicy(h io.Writer, a *Action) {
	if cfg.Logos && settings.Current().JSON {
		if _, err := io.WriteString(h, "logos.json\n"); err != nil {
			base.Fatalf("linkActionID: %v", err)
		}
	}
	if err := capabilities.HashLinkPolicy(h, a.logosLinkPolicy); err != nil {
		base.Fatalf("linkActionID: %v", err)
	}
	if origin := logosTestPackageOrigin(a.Package); origin != "" {
		if _, err := fmt.Fprintf(h, "logostestpackage %q\n", origin); err != nil {
			base.Fatalf("linkActionID: %v", err)
		}
	}
}

func logosLinkCapFlag(ldflags []string, a *Action) ([]string, error) {
	if cfg.BuildN {
		ldflags = capabilities.LinkCapFlag(ldflags, a.Objdir, a.logosLinkPolicy)
	} else {
		var err error
		ldflags, err = capabilities.AppendLinkCapFlag(ldflags, a.Objdir, a.logosLinkPolicy)
		if err != nil {
			return ldflags, err
		}
	}
	if cfg.Logos && settings.Current().JSON {
		ldflags = append(ldflags, "-logos.json")
	}
	if origin := logosTestPackageOrigin(a.Package); origin != "" {
		ldflags = append(ldflags, "-logos.test-package="+origin)
	}
	return ldflags, nil
}

// logosTestPackageOrigin identifies the synthetic external test import from
// loader metadata, so an ordinary package ending in _test keeps its identity.
func logosTestPackageOrigin(p *load.Package) string {
	if !cfg.Logos || p == nil || p.Internal.TestmainGo == nil {
		return ""
	}
	for _, q := range p.Internal.Imports {
		if q.ForTest != "" && p.ImportPath == q.ForTest+".test" && q.ImportPath == q.ForTest+"_test" {
			return q.ForTest
		}
	}
	return ""
}

func logosJSONLink() bool { return cfg.Logos && settings.Current().JSON }

func (sh *Shell) runLink(dir, desc string, env []string, cmdargs ...any) error {
	if !logosJSONLink() {
		return sh.run(dir, desc, env, cmdargs...)
	}

	var stderr bytes.Buffer
	stdout, err := sh.runOutWithStderr(dir, env, &stderr, cmdargs...)
	out, deniedOut := sh.emitLinkDiagnostics(stdout)
	text, deniedErr := sh.emitLinkDiagnostics(stderr.Bytes())
	denied := deniedOut || deniedErr
	if len(out) != 0 && len(text) != 0 && out[len(out)-1] != '\n' {
		out = append(out, '\n')
	}
	out = append(out, text...)
	if err != nil && len(out) == 0 && denied {
		e := &cmdError{}
		if p := sh.pkg(); p != nil {
			e.importPath = p.ImportPath
		}
		return e
	}
	return sh.reportCmd(desc, dir, out, err)
}

func (sh *Shell) emitLinkDiagnostics(stream []byte) ([]byte, bool) {
	text := stream[:0]
	denied := false
	for line := range bytes.Lines(stream) {
		var record struct {
			SchemaVersion string `json:"schema_version"`
			Severity      string `json:"severity"`
			Message       string `json:"message"`
		}
		if !bytes.HasPrefix(bytes.TrimSpace(line), []byte("{")) ||
			json.Unmarshal(line, &record) != nil || record.SchemaVersion != "1.0" ||
			record.Severity == "" || record.Message == "" {
			text = append(text, line...)
			continue
		}
		if record.Severity == "deny" || record.Severity == "forbid" {
			denied = true
		}
		line = append(bytes.TrimSuffix(line, []byte("\n")), '\n')
		if sh.action != nil && sh.action.Mode == "link" && sh.action.output != nil {
			sh.linkDiagnostics = append(sh.linkDiagnostics, line...)
		}
		sh.writeLinkDiagnostics(line)
	}
	return text, denied
}

func (sh *Shell) writeLinkDiagnostics(data []byte) {
	sh.printLock.Lock()
	defer sh.printLock.Unlock()
	os.Stderr.Write(data)
}
