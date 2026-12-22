// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package capabilities

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"cmd/go/internal/logos/config"
)

func testConfigFile() *config.File {
	return &config.File{Capabilities: config.Capabilities{
		TransitiveReflect:       "warn",
		TransitiveExec:          "deny",
		TransitiveNet:           "allow",
		ReflectAllowlist:        []string{"example.com/r/**"},
		TransitiveExecAllowlist: []string{"example.com/x/**"},
	}}
}

// marshalLinkPolicy marshals PolicyForLink(cfgFile, mains) for tests that
// compare marshaled or hashed snapshot output against the policy directly.
func marshalLinkPolicy(t *testing.T, cfgFile *config.File, mains []string) []byte {
	t.Helper()
	data, err := json.Marshal(PolicyForLink(cfgFile, mains))
	if err != nil {
		t.Fatalf("marshal link policy: %v", err)
	}
	return data
}

// linkPolicySHA256 returns the hex-encoded SHA-256 of marshaled policy
// data, matching the digest HashLinkPolicy writes for a snapshot.
func linkPolicySHA256(data []byte) string {
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

type errWriter struct{ err error }

func (w errWriter) Write([]byte) (int, error) { return 0, w.err }

func TestPolicyForLinkMainModules(t *testing.T) {
	mains := []string{"example.com/b", "example.com/a"}
	p := PolicyForLink(testConfigFile(), mains)
	if !slices.Equal(p.MainModules, mains) {
		t.Errorf("MainModules = %q, want %q", p.MainModules, mains)
	}
	if p.TransitiveExec != "deny" || p.TransitiveReflect != "warn" || p.TransitiveNet != "allow" {
		t.Errorf("severities = %q %q %q, want deny warn allow", p.TransitiveExec, p.TransitiveReflect, p.TransitiveNet)
	}
	if !slices.Equal(p.TransitiveExecAllowlist, []string{"example.com/x/**"}) {
		t.Errorf("TransitiveExecAllowlist = %q", p.TransitiveExecAllowlist)
	}
	if !slices.Equal(p.ReflectAllowlist, []string{"example.com/r/**"}) {
		t.Errorf("ReflectAllowlist = %q", p.ReflectAllowlist)
	}
}

func TestPolicyForLinkNilConfigFailsClosed(t *testing.T) {
	p := PolicyForLink(nil, []string{"example.com/m"})
	if p.TransitiveExec != "deny" || p.TransitiveNet != "deny" || p.TransitiveReflect != "warn" {
		t.Errorf("nil config severities = %q %q %q, want deny deny warn", p.TransitiveExec, p.TransitiveNet, p.TransitiveReflect)
	}
}

func TestNestedModuleRoots(t *testing.T) {
	tests := []struct {
		name   string
		mains  []string
		builds []string
		want   []string
	}{
		{
			name:   "nested under main",
			mains:  []string{"example.com/main"},
			builds: []string{"example.com/main", "example.com/main/nested", "example.com/dep"},
			want:   []string{"example.com/main/nested"},
		},
		{
			name:   "prefix without boundary is not nested",
			mains:  []string{"example.com/app"},
			builds: []string{"example.com/app", "example.com/application"},
			want:   nil,
		},
		{
			name:   "nested main stays exempt",
			mains:  []string{"example.com/app", "example.com/app/nested"},
			builds: []string{"example.com/app", "example.com/app/nested", "example.com/app/nested/sub"},
			want:   []string{"example.com/app/nested/sub"},
		},
		{
			name:   "no mains emits nothing",
			mains:  nil,
			builds: []string{"example.com/main/nested"},
			want:   nil,
		},
		{
			name:   "dedupes and sorts",
			mains:  []string{"example.com/main"},
			builds: []string{"example.com/main/z", "example.com/main/a", "example.com/main/z"},
			want:   []string{"example.com/main/a", "example.com/main/z"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := NestedModuleRoots(tc.mains, tc.builds); !slices.Equal(got, tc.want) {
				t.Errorf("NestedModuleRoots(%q, %q) = %q, want %q", tc.mains, tc.builds, got, tc.want)
			}
		})
	}
}

func TestPolicyForLinkEmitsNestedModules(t *testing.T) {
	buildModulesSet.Lock()
	saved := maps.Clone(buildModulesSet.byPath)
	buildModulesSet.byPath = make(map[string]bool)
	buildModulesSet.Unlock()
	t.Cleanup(func() {
		buildModulesSet.Lock()
		defer buildModulesSet.Unlock()
		buildModulesSet.byPath = saved
	})
	NoteBuildModule("example.com/nestemit")
	NoteBuildModule("example.com/nestemit/nested")
	NoteBuildModule("example.com/nestemit/nested/sub")
	p := PolicyForLink(testConfigFile(), []string{"example.com/nestemit"})
	for _, want := range []string{"example.com/nestemit/nested", "example.com/nestemit/nested/sub"} {
		if !slices.Contains(p.NestedModules, want) {
			t.Errorf("NestedModules = %q, missing %q", p.NestedModules, want)
		}
	}
	data, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"nested_modules":["example.com/nestemit/nested"`) {
		t.Errorf("marshaled policy missing nested_modules key: %s", data)
	}
	var back LinkPolicy
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(back.NestedModules, p.NestedModules) {
		t.Errorf("round trip NestedModules = %q, want %q", back.NestedModules, p.NestedModules)
	}
}

func TestHashFlagRoundTrip(t *testing.T) {
	mainsA := []string{"example.com/m"}
	mainsB := []string{"example.com/other"}
	policyA := marshalLinkPolicy(t, testConfigFile(), mainsA)
	policyB := marshalLinkPolicy(t, testConfigFile(), mainsB)

	var hashBufA, hashBufB bytes.Buffer
	if err := HashLinkPolicy(&hashBufA, policyA); err != nil {
		t.Fatal(err)
	}
	if err := HashLinkPolicy(&hashBufB, policyB); err != nil {
		t.Fatal(err)
	}
	hashA := hashBufA.String()
	hashB := hashBufB.String()

	tests := []struct {
		policy []byte
		mains  []string
	}{
		{policy: policyA, mains: mainsA},
		{policy: policyB, mains: mainsB},
	}
	for _, tc := range tests {
		var h bytes.Buffer
		if err := HashLinkPolicy(&h, tc.policy); err != nil {
			t.Fatal(err)
		}
		wantHash := fmt.Sprintf("logoslinkcap %s\n", linkPolicySHA256(tc.policy))
		if h.String() != wantHash {
			t.Fatalf("HashLinkPolicy = %q, want %q", h.String(), wantHash)
		}
		objdir := t.TempDir()
		got, err := AppendLinkCapFlag([]string{"-s"}, objdir, tc.policy)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 2 || got[0] != "-s" {
			t.Fatalf("AppendLinkCapFlag = %q, want [-s -logos.cap=...]", got)
		}
		path := strings.TrimPrefix(got[1], "-logos.cap=")
		if filepath.Dir(path) != objdir {
			t.Fatalf("policy path %q outside objdir %q", path, objdir)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(data, tc.policy) {
			t.Errorf("policy file = %q, want %q", data, tc.policy)
		}
		if gotHash := fmt.Sprintf("logoslinkcap %s\n", linkPolicySHA256(data)); gotHash != h.String() {
			t.Errorf("hash of policy file = %q, want %q", gotHash, h.String())
		}
		var back LinkPolicy
		if err := json.Unmarshal(data, &back); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(back.MainModules, tc.mains) || back.TransitiveExec != "deny" {
			t.Errorf("round trip = %+v, want MainModules %q and TransitiveExec deny", back, tc.mains)
		}
	}

	if hashA == hashB {
		t.Errorf("hashes for different policies are equal: %q", hashA)
	}

	var h2 bytes.Buffer
	if err := HashLinkPolicy(&h2, nil); err != nil {
		t.Fatal(err)
	}
	if h2.Len() != 0 {
		t.Errorf("HashLinkPolicy with nil policy wrote %q, want nothing", h2.String())
	}
	objdir2 := t.TempDir()
	got2, err := AppendLinkCapFlag([]string{"-s"}, objdir2, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got2, []string{"-s"}) {
		t.Errorf("AppendLinkCapFlag with nil policy = %q, want [-s]", got2)
	}
	entries, err := os.ReadDir(objdir2)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("AppendLinkCapFlag with nil policy wrote %d files, want none", len(entries))
	}
}

func TestAppendLinkCapFlagErrorBeforeLink(t *testing.T) {
	policy := marshalLinkPolicy(t, testConfigFile(), []string{"example.com/m"})
	objdir := t.TempDir()
	if err := os.Mkdir(filepath.Join(objdir, "logos-cap.json"), 0755); err != nil {
		t.Fatal(err)
	}
	got, err := AppendLinkCapFlag([]string{"-s"}, objdir, policy)
	if err == nil {
		t.Fatalf("AppendLinkCapFlag err = nil, want error")
	}
	if !slices.Equal(got, []string{"-s"}) {
		t.Errorf("AppendLinkCapFlag = %q, want [-s] (nothing appended)", got)
	}
	writerErr := errors.New("writer broken")
	if gotErr := HashLinkPolicy(errWriter{err: writerErr}, policy); !errors.Is(gotErr, writerErr) {
		t.Errorf("HashLinkPolicy err = %v, want %v", gotErr, writerErr)
	}
}

func TestLinkCapRecordsCgoAllowed(t *testing.T) {
	cgoAllowedSet.Lock()
	savedCgo := maps.Clone(cgoAllowedSet.byPath)
	cgoAllowedSet.Unlock()
	t.Cleanup(func() {
		cgoAllowedSet.Lock()
		cgoAllowedSet.byPath = savedCgo
		cgoAllowedSet.Unlock()
	})
	NoteCgoAllowed("example.com/cgo-probe")
	policy := marshalLinkPolicy(t, testConfigFile(), []string{"example.com/m"})
	objdir := t.TempDir()
	got, err := AppendLinkCapFlag(nil, objdir, policy)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("AppendLinkCapFlag = %q", got)
	}
	data, err := os.ReadFile(strings.TrimPrefix(got[0], "-logos.cap="))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, policy) {
		t.Errorf("policy file = %q, want %q", data, policy)
	}
	var back LinkPolicy
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(back.CgoAllowed, "example.com/cgo-probe") {
		t.Errorf("CgoAllowed = %q, missing %q", back.CgoAllowed, "example.com/cgo-probe")
	}
}

func TestPolicyForLinkSharedPluginInternal(t *testing.T) {
	buildModulesSet.Lock()
	savedBuilds := maps.Clone(buildModulesSet.byPath)
	buildModulesSet.Unlock()
	cgoAllowedSet.Lock()
	savedCgo := maps.Clone(cgoAllowedSet.byPath)
	cgoAllowedSet.Unlock()
	t.Cleanup(func() {
		buildModulesSet.Lock()
		buildModulesSet.byPath = savedBuilds
		buildModulesSet.Unlock()
		cgoAllowedSet.Lock()
		cgoAllowedSet.byPath = savedCgo
		cgoAllowedSet.Unlock()
	})
	tests := []struct {
		name       string
		mains      []string
		builds     []string
		cgo        []string
		wantNested []string
	}{
		{
			name:       "shared workspace with nested dep",
			mains:      []string{"example.com/app", "example.com/lib"},
			builds:     []string{"example.com/app", "example.com/app/nested", "example.com/lib", "example.com/dep"},
			cgo:        []string{"example.com/dep"},
			wantNested: []string{"example.com/app/nested"},
		},
		{
			name:       "plugin with nested dep",
			mains:      []string{"example.com/p"},
			builds:     []string{"example.com/p", "example.com/p/nested", "example.com/dep"},
			wantNested: []string{"example.com/p/nested"},
		},
		{
			name:       "internal-link exe with cgo dep",
			mains:      []string{"example.com/m"},
			builds:     []string{"example.com/m", "example.com/dep"},
			cgo:        []string{"example.com/dep"},
			wantNested: nil,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			buildModulesSet.Lock()
			buildModulesSet.byPath = make(map[string]bool)
			buildModulesSet.Unlock()
			cgoAllowedSet.Lock()
			cgoAllowedSet.byPath = make(map[string]bool)
			cgoAllowedSet.Unlock()
			for _, b := range tc.builds {
				NoteBuildModule(b)
			}
			for _, c := range tc.cgo {
				NoteCgoAllowed(c)
			}
			p := PolicyForLink(testConfigFile(), tc.mains)
			if !slices.Equal(p.MainModules, tc.mains) {
				t.Errorf("MainModules = %q, want %q", p.MainModules, tc.mains)
			}
			if !slices.Equal(p.NestedModules, tc.wantNested) {
				t.Errorf("NestedModules = %q, want %q", p.NestedModules, tc.wantNested)
			}
			if !slices.Equal(p.CgoAllowed, tc.cgo) {
				t.Errorf("CgoAllowed = %q, want %q", p.CgoAllowed, tc.cgo)
			}
			if p.TransitiveReflect != "warn" || p.TransitiveExec != "deny" || p.TransitiveNet != "allow" {
				t.Errorf("severities = %q %q %q, want warn deny allow", p.TransitiveReflect, p.TransitiveExec, p.TransitiveNet)
			}
			data, err := json.Marshal(p)
			if err != nil {
				t.Fatal(err)
			}
			var back LinkPolicy
			if err := json.Unmarshal(data, &back); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(back.MainModules, tc.mains) {
				t.Errorf("round trip MainModules = %q, want %q", back.MainModules, tc.mains)
			}
			if !slices.Equal(back.NestedModules, tc.wantNested) {
				t.Errorf("round trip NestedModules = %q, want %q", back.NestedModules, tc.wantNested)
			}
			if !slices.Equal(back.CgoAllowed, tc.cgo) {
				t.Errorf("round trip CgoAllowed = %q, want %q", back.CgoAllowed, tc.cgo)
			}
		})
	}
}

func TestLinkPolicyPlainGoUnchanged(t *testing.T) {
	// Plain Go actions carry a nil policy because the work snapshot
	// returns before producing bytes in plain mode.
	var h bytes.Buffer
	if err := HashLinkPolicy(&h, nil); err != nil {
		t.Fatal(err)
	}
	if h.Len() != 0 {
		t.Errorf("HashLinkPolicy wrote %q, want nothing", h.String())
	}
	objdir := t.TempDir()
	got, err := AppendLinkCapFlag([]string{"-s"}, objdir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []string{"-s"}) {
		t.Errorf("AppendLinkCapFlag = %q, want [-s]", got)
	}
	if entries, err := os.ReadDir(objdir); err != nil || len(entries) != 0 {
		t.Errorf("AppendLinkCapFlag wrote %d files, want none (err=%v)", len(entries), err)
	}
}
