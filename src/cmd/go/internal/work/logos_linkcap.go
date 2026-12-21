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
	"slices"
	"strings"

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

func logosLinkError(err error) error {
	if cmd, ok := err.(*cmdError); ok && cfg.BuildJSON && cfg.Logos && settings.Current().JSON && cmd.isDiagnosticStream() {
		return linkDiagnosticError{cmd}
	}
	return err
}

type linkDiagnosticError struct {
	*cmdError
}

func (e linkDiagnosticError) Unwrap() error {
	return load.RawStderrError(e.text)
}

func (e *cmdError) isDiagnosticStream() bool {
	if !logosJSONLines(e.text) {
		return false
	}
	for line := range strings.SplitSeq(strings.TrimSuffix(e.text, "\n"), "\n") {
		var record struct {
			SchemaVersion string `json:"schema_version"`
			Severity      string `json:"severity"`
			RuleID        string `json:"rule_id"`
			Message       string `json:"message"`
		}
		if json.Unmarshal([]byte(line), &record) != nil || record.SchemaVersion == "" ||
			record.Severity == "" || record.RuleID == "" || record.Message == "" {
			return false
		}
	}
	return true
}
