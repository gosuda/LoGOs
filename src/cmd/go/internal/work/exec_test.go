// Copyright 2011 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package work

import (
	"bytes"
	"cmd/go/internal/cfg"
	"cmd/go/internal/load"
	"cmd/go/internal/logos/capabilities"
	"cmd/go/internal/modinfo"
	"cmd/go/internal/modload"
	"cmd/internal/objabi"
	"cmd/internal/sys"
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestEncodeArgs(t *testing.T) {
	t.Parallel()
	tests := []struct {
		arg, want string
	}{
		{"", `""`},
		{"hello", "hello"},
		{"hello\n", "\"hello\n\""},
		{"hello\\", `"hello\\"`},
		{"hello\nthere", "\"hello\nthere\""},
		{"\\\n", "\"\\\\\n\""},
		{"hello world", `"hello world"`},
		{"hello\tthere", "\"hello\tthere\""},
		{`hello"there`, `"hello\"there"`},
		{"hello$there", `"hello\$there"`},
		{"hello`there", "\"hello\\`there\""},
		{"simple", "simple"},
	}
	for _, test := range tests {
		if got := encodeArg(test.arg); got != test.want {
			t.Errorf("encodeArg(%q) = %q, want %q", test.arg, got, test.want)
		}
	}
}

func TestEncodeDecode(t *testing.T) {
	t.Parallel()
	tests := []string{
		"",
		"hello",
		"hello\\there",
		"hello\nthere",
		"hello 中国",
		"hello \n中\\国",
		"hello$world",
		"hello`world",
		`hello"world`,
	}
	for _, arg := range tests {
		encoded := encodeArg(arg)
		args := objabi.ParseArgs([]byte(encoded))
		if len(args) != 1 || args[0] != arg {
			t.Errorf("ParseArgs(encodeArg(%q)) = %q (encoded: %q)", arg, args, encoded)
		}
	}
}

func TestEncodeDecodeFuzz(t *testing.T) {
	if testing.Short() {
		t.Skip("fuzz test is slow")
	}
	t.Parallel()

	nRunes := sys.ExecArgLengthLimit + 100
	rBuffer := make([]rune, nRunes)
	buf := bytes.NewBuffer([]byte(string(rBuffer)))

	seed := time.Now().UnixNano()
	t.Logf("rand seed: %v", seed)
	rng := rand.New(rand.NewSource(seed))

	for i := 0; i < 50; i++ {
		// Generate a random string of runes.
		buf.Reset()
		for buf.Len() < sys.ExecArgLengthLimit+1 {
			var r rune
			for {
				r = rune(rng.Intn(utf8.MaxRune + 1))
				if utf8.ValidRune(r) {
					break
				}
			}
			fmt.Fprintf(buf, "%c", r)
		}
		arg := buf.String()

		encoded := encodeArg(arg)
		args := objabi.ParseArgs([]byte(encoded))
		if len(args) != 1 || args[0] != arg {
			t.Errorf("[%d] ParseArgs(encodeArg(%q)) = %q [seed: %v]", i, arg, args, seed)
		}
	}
}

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

func TestLogosSharedLinkActionIDPolicy(t *testing.T) {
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
