// Copyright 2011 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package work

import (
	"cmd/go/internal/cfg"
	"cmd/go/internal/load"
	"cmd/go/internal/modinfo"
	"cmd/go/internal/modload"
	"internal/testenv"
	"os"
	"path/filepath"
	"testing"
)

func TestLogosSharedLinkActionIDPolicy(t *testing.T) {
	testenv.MustHaveGoBuild(t)
	savedLogos := cfg.Logos
	savedToolchain := cfg.BuildToolchainName
	cfg.Logos = true
	if cfg.BuildToolchainName == "" {
		cfg.BuildToolchainName = "gc"
	}
	t.Cleanup(func() {
		cfg.Logos = savedLogos
		cfg.BuildToolchainName = savedToolchain
	})
	ld := modload.NewLoader()
	b := NewBuilder(t.TempDir(), nil)
	input := filepath.Join(t.TempDir(), "pkg.a")
	if err := os.WriteFile(input, []byte("!<arch>\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	const allowNet = `
[capabilities]
transitive_net = "allow"
transitive_exec = "deny"
transitive_reflect = "warn"
`
	const denyNet = `
[capabilities]
transitive_net = "deny"
transitive_exec = "deny"
transitive_reflect = "warn"
`
	rootAllow := writeLinkPolicyTestRoot(t, allowNet)
	rootDeny := writeLinkPolicyTestRoot(t, denyNet)

	t.Run("policy changes shared action ID", func(t *testing.T) {
		makeShared := func(p *load.Package) *Action {
			top := []*Action{{Mode: "build", Package: p, built: input}}
			shared := linkPolicyTestSharedAction(t, top)
			if err := logosSnapshotLinkPolicy(ld, shared); err != nil {
				t.Fatalf("logosSnapshotLinkPolicy: %v", err)
			}
			return shared
		}
		allow := makeShared(linkPolicyTestPackage(rootAllow, "example.com/a"))
		deny := makeShared(linkPolicyTestPackage(rootDeny, "example.com/a"))
		if got := linkPolicyTestPolicy(t, allow).TransitiveNet; got != "allow" {
			t.Fatalf("allow policy TransitiveNet = %q, want %q", got, "allow")
		}
		if got := linkPolicyTestPolicy(t, deny).TransitiveNet; got != "deny" {
			t.Fatalf("deny policy TransitiveNet = %q, want %q", got, "deny")
		}
		if allowID, denyID := b.linkSharedActionID(allow), b.linkSharedActionID(deny); allowID == denyID {
			t.Fatalf("linkSharedActionID = %x for both allow and deny policies, want different", allowID)
		}
	})

	t.Run("ownerless shared action ID ignores cwd configs", func(t *testing.T) {
		makeShared := func(root string) *Action {
			p := &load.Package{PackagePublic: load.PackagePublic{
				ImportPath: "example.com/dep",
				Dir:        root,
				Module:     &modinfo.ModulePublic{Path: "example.com/dep", Dir: root},
			}}
			top := []*Action{{Mode: "build", Package: p, built: input}}
			shared := linkPolicyTestSharedAction(t, top)
			owners := logosSharedLinkOwners(shared.Deps[0].Deps)
			if len(owners) != 1 || owners[0] != nil {
				t.Fatalf("logosSharedLinkOwners(shared.Deps[0].Deps) = %v, want [nil] empty-owner default; non-main dep must not be selected", owners)
			}
			if err := logosSnapshotLinkPolicy(ld, shared); err != nil {
				t.Fatalf("logosSnapshotLinkPolicy: %v", err)
			}
			return shared
		}
		allow := makeShared(rootAllow)
		deny := makeShared(rootDeny)
		policy := linkPolicyTestPolicy(t, allow)
		if policy.TransitiveReflect != "warn" || policy.TransitiveExec != "deny" || policy.TransitiveNet != "deny" {
			t.Fatalf("ownerless policy = %+v, want built-in defaults", policy)
		}
		if len(policy.ReflectAllowlist) != 0 || len(policy.TransitiveExecAllowlist) != 0 || len(policy.TransitiveNetAllowlist) != 0 {
			t.Fatalf("ownerless policy allowlists = %+v, want empty", policy)
		}
		if allowID, denyID := b.linkSharedActionID(allow), b.linkSharedActionID(deny); allowID != denyID {
			t.Fatalf("ownerless linkSharedActionID = %x for allow config and %x for deny config, want equal", allowID, denyID)
		}
	})
}
