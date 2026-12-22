// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package work

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"cmd/go/internal/cfg"
	"cmd/go/internal/load"
	"cmd/go/internal/logos/capabilities"
	"cmd/go/internal/logos/settings"
	"cmd/go/internal/modinfo"
	"cmd/go/internal/modload"
)

func writeLinkPolicyTestRoot(t *testing.T, toml string) string {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "logos.toml"), []byte(toml), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func linkPolicyTestPackage(root, modulePath string) *load.Package {
	return &load.Package{PackagePublic: load.PackagePublic{ImportPath: modulePath, Dir: root, Module: &modinfo.ModulePublic{Path: modulePath, Main: true, Dir: root}}}
}

func linkPolicyTestAction(t *testing.T, p *load.Package) *Action {
	t.Helper()
	return &Action{
		Mode:    "link",
		Package: p,
		Objdir:  t.TempDir(),
		Deps:    []*Action{{Mode: "build", Package: p}},
	}
}

func linkPolicyTestSharedAction(t *testing.T, top []*Action) *Action {
	t.Helper()
	group := &Action{Mode: "go build", Deps: top}
	fake := &load.Package{}
	fake.Internal.CmdlinePkg = true
	return &Action{
		Mode:    "go build -buildmode=shared",
		Package: fake,
		Objdir:  t.TempDir(),
		Deps:    []*Action{group},
	}
}

func linkPolicyTestPolicy(t *testing.T, a *Action) capabilities.LinkPolicy {
	t.Helper()
	args, err := logosLinkCapFlag([]string{"-s"}, a)
	if err != nil {
		t.Fatalf("logosLinkCapFlag: %v", err)
	}
	var capPath string
	for _, arg := range args {
		if strings.HasPrefix(arg, "-logos.cap=") {
			capPath = strings.TrimPrefix(arg, "-logos.cap=")
			break
		}
	}
	if capPath == "" {
		t.Fatalf("logosLinkCapFlag(%v) = %v, want a -logos.cap= flag", []string{"-s"}, args)
	}
	if dir := filepath.Dir(capPath); dir != a.Objdir {
		t.Fatalf("logosLinkCapFlag cap path %q has dir %q, want %q", capPath, dir, a.Objdir)
	}
	data, err := os.ReadFile(capPath)
	if err != nil {
		t.Fatal(err)
	}
	var policy capabilities.LinkPolicy
	if err := json.Unmarshal(data, &policy); err != nil {
		t.Fatal(err)
	}
	return policy
}

func assertLinkPolicyTestAbsent(t *testing.T, a *Action) {
	t.Helper()
	got, err := logosLinkCapFlag([]string{"-s"}, a)
	if err != nil {
		t.Fatalf("logosLinkCapFlag: %v", err)
	}
	if !slices.Equal(got, []string{"-s"}) {
		t.Fatalf("logosLinkCapFlag([\"-s\"]) = %v, want %v", got, []string{"-s"})
	}
	if _, err := os.Stat(filepath.Join(a.Objdir, "logos-cap.json")); !os.IsNotExist(err) {
		t.Fatalf("os.Stat(%q) error = %v, want IsNotExist", filepath.Join(a.Objdir, "logos-cap.json"), err)
	}
	var buf bytes.Buffer
	logosHashLinkPolicy(&buf, a)
	if buf.Len() != 0 {
		t.Fatalf("logosHashLinkPolicy wrote %q, want nothing", buf.String())
	}
}

func linkPolicyTestHash(t *testing.T, a *Action) string {
	t.Helper()
	var buf bytes.Buffer
	logosHashLinkPolicy(&buf, a)
	got := buf.String()
	if !strings.HasPrefix(got, "logoslinkcap ") {
		t.Fatalf("logosHashLinkPolicy = %q, want prefix %q", got, "logoslinkcap ")
	}
	return got
}

func TestLogosSnapshotLinkPolicyActionOwned(t *testing.T) {
	savedLogos := cfg.Logos
	cfg.Logos = true
	t.Cleanup(func() { cfg.Logos = savedLogos })
	ld := modload.NewLoader()

	const allowNet = `
[capabilities]
transitive_net = "allow"
transitive_exec = "deny"
transitive_reflect = "warn"
reflect_allowlist = ["example.com/z/**", "example.com/a/**", "example.com/a/**"]
`
	const allowNetReordered = `
[capabilities]
transitive_net = "allow"
transitive_exec = "deny"
transitive_reflect = "warn"
reflect_allowlist = ["example.com/a/**", "example.com/z/**"]
`
	const denyNet = `
[capabilities]
transitive_net = "deny"
transitive_exec = "deny"
transitive_reflect = "warn"
reflect_allowlist = ["example.com/a/**", "example.com/z/**"]
`

	rootAllow := writeLinkPolicyTestRoot(t, allowNet)
	rootAllowReordered := writeLinkPolicyTestRoot(t, allowNetReordered)
	rootDeny := writeLinkPolicyTestRoot(t, denyNet)

	pkgAllow := linkPolicyTestPackage(rootAllow, "example.com/a")
	pkgAllowReordered := linkPolicyTestPackage(rootAllowReordered, "example.com/b")
	pkgDeny := linkPolicyTestPackage(rootDeny, "example.com/b")

	t.Run("independent actions", func(t *testing.T) {
		actionAllow := linkPolicyTestAction(t, pkgAllow)
		if err := logosSnapshotLinkPolicy(ld, actionAllow); err != nil {
			t.Fatalf("logosSnapshotLinkPolicy(allow action): %v", err)
		}
		hashAllowBefore := linkPolicyTestHash(t, actionAllow)

		actionDeny := linkPolicyTestAction(t, pkgDeny)
		if err := logosSnapshotLinkPolicy(ld, actionDeny); err != nil {
			t.Fatalf("logosSnapshotLinkPolicy(deny action): %v", err)
		}

		hashAllowAfter := linkPolicyTestHash(t, actionAllow)
		if hashAllowAfter != hashAllowBefore {
			t.Fatalf("allow action hash changed after deny snapshot: %q != %q", hashAllowAfter, hashAllowBefore)
		}
		hashDeny := linkPolicyTestHash(t, actionDeny)
		if hashDeny == hashAllowAfter {
			t.Fatalf("deny action hash = %q, want different from allow action hash %q", hashDeny, hashAllowAfter)
		}

		policyAllow := linkPolicyTestPolicy(t, actionAllow)
		if policyAllow.TransitiveNet != "allow" || policyAllow.TransitiveExec != "deny" {
			t.Fatalf("allow policy = %+v, want TransitiveNet=allow TransitiveExec=deny", policyAllow)
		}
		policyDeny := linkPolicyTestPolicy(t, actionDeny)
		if policyDeny.TransitiveNet != "deny" {
			t.Fatalf("deny policy = %+v, want TransitiveNet=deny", policyDeny)
		}
	})

	t.Run("shared equal roots ignore transitive", func(t *testing.T) {
		compileAllow := &Action{Mode: "build", Package: pkgAllow, Deps: []*Action{{Mode: "build", Package: pkgDeny}}}
		depPkg := &load.Package{PackagePublic: load.PackagePublic{ImportPath: "example.com/dep", Module: &modinfo.ModulePublic{Path: "example.com/dep", Dir: rootDeny}}}
		stdPkg := &load.Package{PackagePublic: load.PackagePublic{ImportPath: "runtime/cgo", Standard: true}}
		top := []*Action{
			compileAllow,
			{Mode: "build", Package: pkgAllowReordered},
			{Mode: "build", Package: depPkg},
			{Mode: "build", Package: stdPkg},
		}
		shared := linkPolicyTestSharedAction(t, top)
		if err := logosSnapshotLinkPolicy(ld, shared); err != nil {
			t.Fatalf("logosSnapshotLinkPolicy(shared action): %v", err)
		}
		policy := linkPolicyTestPolicy(t, shared)
		if policy.TransitiveNet != "allow" {
			t.Fatalf("shared policy TransitiveNet = %q, want %q", policy.TransitiveNet, "allow")
		}
		if want := []string{"example.com/a/**", "example.com/z/**"}; !slices.Equal(policy.ReflectAllowlist, want) {
			t.Fatalf("shared policy ReflectAllowlist = %v, want %v", policy.ReflectAllowlist, want)
		}
	})

	t.Run("shared conflict", func(t *testing.T) {
		top := []*Action{
			{Mode: "build", Package: pkgAllow},
			{Mode: "build", Package: pkgDeny},
		}
		shared := linkPolicyTestSharedAction(t, top)
		err := logosSnapshotLinkPolicy(ld, shared)
		if err == nil {
			t.Fatalf("logosSnapshotLinkPolicy(shared conflict) = nil, want error %q", "logos: conflicting workspace capability policies for shared output")
		}
		if err.Error() != "logos: conflicting workspace capability policies for shared output" {
			t.Fatalf("logosSnapshotLinkPolicy(shared conflict) error = %q, want %q", err.Error(), "logos: conflicting workspace capability policies for shared output")
		}
		assertLinkPolicyTestAbsent(t, shared)
	})

	t.Run("malformed and unreadable config", func(t *testing.T) {
		rootBad := writeLinkPolicyTestRoot(t, "[capabilities\ntransitive_net = \"allow\"\n")
		pkgBad := linkPolicyTestPackage(rootBad, "example.com/bad")
		actionBad := linkPolicyTestAction(t, pkgBad)
		err := logosSnapshotLinkPolicy(ld, actionBad)
		if err == nil {
			t.Fatalf("logosSnapshotLinkPolicy(malformed config) = nil, want error containing %q", "logos.toml")
		}
		if !strings.Contains(err.Error(), "logos.toml") {
			t.Fatalf("logosSnapshotLinkPolicy(malformed config) error = %q, want containing %q", err.Error(), "logos.toml")
		}
		assertLinkPolicyTestAbsent(t, actionBad)

		root := t.TempDir()
		if err := os.Mkdir(filepath.Join(root, "logos.toml"), 0o777); err != nil {
			t.Fatal(err)
		}
		pkgUnreadable := linkPolicyTestPackage(root, "example.com/unreadable")
		actionUnreadable := linkPolicyTestAction(t, pkgUnreadable)
		err = logosSnapshotLinkPolicy(ld, actionUnreadable)
		if err == nil {
			t.Fatalf("logosSnapshotLinkPolicy(unreadable config) = nil, want error containing %q", filepath.Join(root, "logos.toml"))
		}
		if !strings.Contains(err.Error(), filepath.Join(root, "logos.toml")) {
			t.Fatalf("logosSnapshotLinkPolicy(unreadable config) error = %q, want containing %q", err.Error(), filepath.Join(root, "logos.toml"))
		}
		assertLinkPolicyTestAbsent(t, actionUnreadable)
	})

	t.Run("synthetic test main", func(t *testing.T) {
		xtest := &load.Package{PackagePublic: load.PackagePublic{ImportPath: "example.com/a_test", ForTest: "example.com/a", Module: &modinfo.ModulePublic{Path: "example.com/a", Main: true, Dir: rootAllow}}}
		testmainBytes := []byte("package main\n")
		testmain := &load.Package{PackagePublic: load.PackagePublic{ImportPath: "example.com/a.test", Name: "main"}, Internal: load.PackageInternal{TestmainGo: &testmainBytes, Imports: []*load.Package{xtest}}}
		action := linkPolicyTestAction(t, testmain)
		if err := logosSnapshotLinkPolicy(ld, action); err != nil {
			t.Fatalf("logosSnapshotLinkPolicy(synthetic test main): %v", err)
		}
		flags, err := logosLinkCapFlag([]string{"-s"}, action)
		if err != nil {
			t.Fatalf("logosLinkCapFlag(synthetic test main): %v", err)
		}
		if !slices.Contains(flags, "-logos.test-package=example.com/a") {
			t.Fatalf("logosLinkCapFlag(synthetic test main) = %v, want containing %q", flags, "-logos.test-package=example.com/a")
		}
		decoded := linkPolicyTestPolicy(t, action)
		if decoded.TransitiveNet != "allow" {
			t.Fatalf("synthetic test main policy TransitiveNet = %q, want %q", decoded.TransitiveNet, "allow")
		}
		hash := linkPolicyTestHash(t, action)
		if !strings.Contains(hash, `logostestpackage "example.com/a"`) {
			t.Fatalf("logosHashLinkPolicy(synthetic test main) = %q, want containing %q", hash, `logostestpackage "example.com/a"`)
		}
	})

	t.Run("plain go neighbor", func(t *testing.T) {
		cfg.Logos = false
		defer func() { cfg.Logos = true }()
		action := linkPolicyTestAction(t, pkgAllow)
		if err := logosSnapshotLinkPolicy(ld, action); err != nil {
			t.Fatalf("logosSnapshotLinkPolicy(plain go neighbor): %v", err)
		}
		assertLinkPolicyTestAbsent(t, action)
	})
}

func TestLogosSharedLinkOwnersCmdlineFiles(t *testing.T) {
	mainPkg := linkPolicyTestPackage(t.TempDir(), "example.com/a")
	cmdlinePkg := &load.Package{PackagePublic: load.PackagePublic{ImportPath: "command-line-arguments"}, Internal: load.PackageInternal{CmdlineFiles: true}}
	owners := logosSharedLinkOwners([]*Action{
		{Mode: "build", Package: cmdlinePkg},
		{Mode: "build", Package: cmdlinePkg},
		{Mode: "build", Package: mainPkg},
	})
	if want := []*load.Package{cmdlinePkg, mainPkg}; !slices.Equal(owners, want) {
		t.Fatalf("logosSharedLinkOwners(build actions) = %v, want %v", owners, want)
	}
}

func TestLogosCaptureLinkPolicyConfigError(t *testing.T) {
	savedLogos := cfg.Logos
	cfg.Logos = true
	t.Cleanup(func() { cfg.Logos = savedLogos })
	ld := modload.NewLoader()
	actorErr := func(b *Builder, a *Action) error {
		logosCaptureLinkPolicy(b, ld, a)
		if a.Actor == nil {
			t.Fatalf("logosCaptureLinkPolicy(%s) left Actor nil, want failing actor", a.Package.ImportPath)
		}
		return a.Actor.Act(b, context.Background(), a)
	}
	const badToml = "[capabilities\ntransitive_net = \"allow\"\n"

	rootClaimed := writeLinkPolicyTestRoot(t, badToml)
	if !settings.ModuleAt(rootClaimed).ClaimError() {
		t.Fatal("first ClaimError on claimed root = false, want true")
	}
	claimedAction := linkPolicyTestAction(t, linkPolicyTestPackage(rootClaimed, "example.com/sibling"))
	err := actorErr(&Builder{}, claimedAction)
	cmdErr, ok := err.(*cmdError)
	if !ok {
		t.Fatalf("logosCaptureLinkPolicy(load-claimed sibling) = %T (%v), want *cmdError", err, err)
	}
	if cmdErr.Error() != "" || cmdErr.ImportPath() != "example.com/sibling" {
		t.Fatalf("logosCaptureLinkPolicy(load-claimed sibling) = %q importpath %q, want empty message and %q", cmdErr.Error(), cmdErr.ImportPath(), "example.com/sibling")
	}

	claimedErr := logosSnapshotLinkPolicy(ld, linkPolicyTestAction(t, linkPolicyTestPackage(rootClaimed, "example.com/probe")))
	if claimedErr == nil {
		t.Fatal("logosSnapshotLinkPolicy(claimed root) = nil, want error")
	}
	claimingPkg := linkPolicyTestPackage(rootClaimed, "example.com/claiming")
	claimingPkg.Error = &load.PackageError{Err: claimedErr}
	claimingAction := linkPolicyTestAction(t, claimingPkg)
	err = actorErr(&Builder{}, claimingAction)
	if err != claimedErr {
		t.Fatalf("logosCaptureLinkPolicy(claiming owner) = %v, want full error %v", err, claimedErr)
	}

	rootFresh := writeLinkPolicyTestRoot(t, badToml)
	firstAction := linkPolicyTestAction(t, linkPolicyTestPackage(rootFresh, "example.com/first"))
	err = actorErr(&Builder{}, firstAction)
	if err == nil || !strings.Contains(err.Error(), "logos.toml") {
		t.Fatalf("logosCaptureLinkPolicy(first claim) = %v, want error containing logos.toml", err)
	}
	secondAction := linkPolicyTestAction(t, linkPolicyTestPackage(rootFresh, "example.com/second"))
	err = actorErr(&Builder{}, secondAction)
	cmdErr, ok = err.(*cmdError)
	if !ok {
		t.Fatalf("logosCaptureLinkPolicy(second) = %T (%v), want *cmdError", err, err)
	}
	if cmdErr.Error() != "" || cmdErr.ImportPath() != "example.com/second" {
		t.Fatalf("logosCaptureLinkPolicy(second) = %q importpath %q, want empty message and %q", cmdErr.Error(), cmdErr.ImportPath(), "example.com/second")
	}

	rootAllow := writeLinkPolicyTestRoot(t, badToml)
	allowAction := linkPolicyTestAction(t, linkPolicyTestPackage(rootAllow, "example.com/allow"))
	err = actorErr(&Builder{AllowErrors: true}, allowAction)
	if err == nil || !strings.Contains(err.Error(), "logos.toml") {
		t.Fatalf("logosCaptureLinkPolicy(AllowErrors) = %v, want error containing logos.toml", err)
	}
}

func TestEmitLinkDiagnosticsDenied(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	savedStderr := os.Stderr
	os.Stderr = w
	defer func() {
		os.Stderr = savedStderr
		w.Close()
		written, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Errorf("reading captured stderr: %v", err)
			return
		}
		for _, severity := range []string{"warn", "deny", "forbid"} {
			if got := strings.Count(string(written), `"severity":"`+severity+`"`); got != 1 {
				t.Errorf("captured stderr contains %q %d times, want 1: %q", severity, got, written)
			}
		}
	}()
	sh := NewShell(t.TempDir(), nil)
	record := func(severity string) []byte {
		return []byte(`{"schema_version":"1.0","severity":"` + severity + `","rule_id":"capabilities::x","message":"m"}` + "\n")
	}
	if text, denied := sh.emitLinkDiagnostics(record("warn")); denied || len(text) != 0 {
		t.Fatalf("emitLinkDiagnostics(warn) = %q, %v, want no plain text and denied=false", text, denied)
	}
	for _, severity := range []string{"deny", "forbid"} {
		if text, denied := sh.emitLinkDiagnostics(record(severity)); !denied || len(text) != 0 {
			t.Fatalf("emitLinkDiagnostics(%s) = %q, %v, want no plain text and denied=true", severity, text, denied)
		}
	}
	if text, denied := sh.emitLinkDiagnostics([]byte("plain\n")); denied || string(text) != "plain\n" {
		t.Fatalf("emitLinkDiagnostics(plain) = %q, %v, want %q and denied=false", text, denied, "plain\n")
	}
}
