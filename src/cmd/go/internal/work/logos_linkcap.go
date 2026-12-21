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
)

func logosSharedLinkOwners(topLevel []*Action) []*load.Package {
	seen := make(map[string]bool)
	var owners []*load.Package
	for _, dep := range topLevel {
		p := dep.Package
		if p == nil || p.Standard || p.Module == nil || !p.Module.Main || seen[p.Module.Path] {
			continue
		}
		seen[p.Module.Path] = true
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
			return errors.New("logos: conflicting workspace capability policies for shared output")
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
// missing policy. Otherwise, it calls base.Fatal(err).
func logosCaptureLinkPolicy(b *Builder, ld *modload.Loader, a *Action) {
	if err := logosSnapshotLinkPolicy(ld, a); err != nil {
		if b.AllowErrors {
			a.Actor = ActorFunc(func(_ *Builder, _ context.Context, _ *Action) error {
				return err
			})
			return
		}
		base.Fatal(err)
	}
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
	hadOutput := len(stdout) != 0 || stderr.Len() != 0
	out := sh.emitLinkDiagnostics(stdout)
	text := sh.emitLinkDiagnostics(stderr.Bytes())
	if len(out) != 0 && len(text) != 0 && out[len(out)-1] != '\n' {
		out = append(out, '\n')
	}
	out = append(out, text...)
	if err != nil && hadOutput && len(out) == 0 {
		e := &cmdError{}
		if p := sh.pkg(); p != nil {
			e.importPath = p.ImportPath
		}
		return e
	}
	return sh.reportCmd(desc, dir, out, err)
}

func (sh *Shell) emitLinkDiagnostics(stream []byte) []byte {
	text := stream[:0]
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
		line = append(bytes.TrimSuffix(line, []byte("\n")), '\n')
		if sh.action != nil && sh.action.Mode == "link" && sh.action.output != nil {
			sh.linkDiagnostics = append(sh.linkDiagnostics, line...)
		}
		sh.writeLinkDiagnostics(line)
	}
	return text
}

func (sh *Shell) writeLinkDiagnostics(data []byte) {
	sh.printLock.Lock()
	defer sh.printLock.Unlock()
	os.Stderr.Write(data)
}
