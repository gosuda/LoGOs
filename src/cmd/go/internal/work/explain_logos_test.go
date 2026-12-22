// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package work

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"go/build"
	"internal/testenv"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"cmd/go/internal/cache"
	"cmd/go/internal/cfg"
	"cmd/go/internal/load"
	"cmd/internal/buildid"
)

func explainTestDigest(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func explainTestRecord(key, action string, outcome explainOutcome, changed map[string]string) explainRecord {
	r := explainRecord{Key: key, Action: action, Outcome: outcome, Groups: make(map[string]string, len(explainGroups))}
	for _, g := range explainGroups {
		v := changed[g]
		if v == "" {
			v = "base"
		}
		r.Groups[g] = explainTestDigest(g + "=" + v)
	}
	return r
}

func explainTestTrace(recs ...explainRecord) explainTrace {
	return explainTrace{Version: explainCacheVersion, Records: recs}
}

func TestExplainCompareNamesFirstChangedGroup(t *testing.T) {
	old := explainTestTrace(explainTestRecord("build p", "A1", outcomeHit, nil))
	cur := explainTestTrace(explainTestRecord("build p", "A2", outcomeHit, map[string]string{"flags": "-N", "sources": "x"}))
	got := explainCompare(old, cur)
	want := []string{"build p: action changed; first changed group flags; observed hit"}
	if !slices.Equal(got, want) {
		t.Fatalf("explainCompare = %q, want %q", got, want)
	}
}

func TestExplainCompareSameActionLostOutput(t *testing.T) {
	old := explainTestTrace(explainTestRecord("build p", "A1", outcomeHit, nil))
	cur := explainTestTrace(explainTestRecord("build p", "A1", outcomeIncomplete, nil))
	got := explainCompare(old, cur)
	want := []string{"build p: same action; outcome hit -> incomplete"}
	if !slices.Equal(got, want) {
		t.Fatalf("explainCompare = %q, want %q", got, want)
	}
}

func TestExplainCompareNoPriorAndRemoved(t *testing.T) {
	old := explainTestTrace(explainTestRecord("build r", "R1", outcomeHit, nil))
	cur := explainTestTrace(explainTestRecord("build q", "Q1", outcomeAbsent, nil))
	got := explainCompare(old, cur)
	want := []string{"build q: no prior action; observed absent", "build r: absent from new trace"}
	if !slices.Equal(got, want) {
		t.Fatalf("explainCompare = %q, want %q", got, want)
	}
}

func TestExplainCompareAuxiliaryAfterHit(t *testing.T) {
	r := explainTestRecord("build p", "A", outcomeHit, nil)
	old := explainTestTrace(r)
	r.Auxiliary = true
	got := explainCompare(old, explainTestTrace(r))
	if !slices.Equal(got, []string{"build p: same action; outcome hit -> hit+auxiliary"}) {
		t.Fatalf("lost auxiliary work after an archive hit: %q", got)
	}
}

func TestExplainLookupLostPayload(t *testing.T) {
	if os.Getenv("GO_TEST_LOGOS_CACHE_CHILD") != "1" {
		t.Setenv("GODEBUG", "")
		runCacheReasonChild(t, "^TestExplainLookupLostPayload$")
		return
	}
	c, err := cache.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	id := cache.ActionID{1}
	check := func(want explainOutcome) {
		t.Helper()
		_, got, err := explainLookup(c, id)
		if err == nil || got != want {
			t.Fatalf("failed lookup: outcome %q, error %v; want %q", got, err, want)
		}
	}
	check(outcomeAbsent)
	if err := cache.PutBytes(c, id, []byte("cached output")); err != nil {
		t.Fatal(err)
	}
	file, _, err := cache.GetFile(c, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(file, 1); err != nil {
		t.Fatal(err)
	}
	check(outcomeIncomplete)
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	check(outcomeMissing)
}

func TestExplainVerifyBypass(t *testing.T) {
	if os.Getenv("GO_TEST_LOGOS_CACHE_CHILD") != "1" {
		t.Setenv("GODEBUG", "gocacheverify=1")
		runCacheReasonChild(t, "^TestExplainVerifyBypass$")
		return
	}
	_, got, err := explainLookup(cache.Default(), cache.ActionID{1})
	if !errors.Is(err, cache.ErrVerifyMode) || got != outcomeBypass {
		t.Fatalf("verification reported as %q: %v", got, err)
	}
}

func TestExplainArchiveHitWithoutVetInputs(t *testing.T) {
	testenv.MustHaveGoBuild(t)
	if os.Getenv("GO_TEST_LOGOS_CACHE_CHILD") != "1" {
		t.Setenv("GODEBUG", "")
		runCacheReasonChild(t, "^TestExplainArchiveHitWithoutVetInputs$")
		return
	}
	b := NewBuilder(t.TempDir(), nil)
	defer b.Close()
	explainState.file = filepath.Join(t.TempDir(), "trace")
	p := &load.Package{Dir: t.TempDir(), ImportPath: "example/p"}
	p.Internal.Build = new(build.Package)
	check := &Action{Mode: "check cache", Package: p}
	id, _, _, _, _, err := b.buildActionID(check)
	if err != nil {
		t.Fatal(err)
	}
	warmCacheReasonAction(t, id)
	a := &Action{Mode: "build", Package: p, needVet: true, needBuild: true, Objdir: b.NewObjdir()}
	pr, err := b.checkCacheForBuild(check, a, "")
	if err != nil {
		t.Fatal(err)
	}
	if r := explainState.records["build example/p"]; pr.need != needVet || r.Outcome != outcomeHit || !r.Auxiliary {
		t.Fatalf("archive hit with missing vet metadata: need %b, trace %+v", pr.need, r)
	}
	cfg.BuildA = true
	forced := &Action{Mode: "build", Package: p}
	if b.useCache(forced, id, "", false) || explainState.records["build example/p"].Outcome != outcomeBypass {
		t.Fatal("-a did not bypass the warm archive")
	}
	cfg.BuildA = false
	p.Internal.Gcflags = []string{"-N"}
	invalidID, _, _, _, _, err := b.buildActionID(check)
	if err != nil {
		t.Fatal(err)
	}
	if err := cache.PutBytes(cache.Default(), invalidID, []byte("bad")); err != nil {
		t.Fatal(err)
	}
	invalid := &Action{Mode: "build", Package: p}
	if b.useCache(invalid, invalidID, "", false) || explainState.records["build example/p"].Outcome != outcomeInvalidID {
		t.Fatal("an indexed, full-size payload without a readable build ID was not identified")
	}
}

func TestExplainLinkOnlyEdit(t *testing.T) {
	testenv.MustHaveGoBuild(t)
	if os.Getenv("GO_TEST_LOGOS_CACHE_CHILD") != "1" {
		t.Setenv("GODEBUG", "")
		runCacheReasonChild(t, "^TestExplainLinkOnlyEdit$")
		return
	}
	b := NewBuilder(t.TempDir(), nil)
	defer b.Close()
	p := &load.Package{Name: "main", ImportPath: "example/app", Dir: t.TempDir()}
	main := &Action{Mode: "build", Package: p}
	mainID, _, _, _, _, err := b.buildActionID(main)
	if err != nil {
		t.Fatal(err)
	}
	main.buildID = warmCacheReasonAction(t, mainID)
	link := &Action{Mode: "link", Package: p, Deps: []*Action{main}}
	plain := b.linkActionID(link)
	explainState.file = filepath.Join(t.TempDir(), "trace")
	id := b.linkActionID(link)
	if plain != id {
		t.Fatal("tracing changed the link ID")
	}
	b.useCache(link, id, "", false)
	first := explainState.records["link example/app"]
	p.Internal.Ldflags = []string{"-X", "main.label=sentinel446"}
	edited, _, _, _, _, err := b.buildActionID(main)
	if err != nil {
		t.Fatal(err)
	}
	if edited != mainID {
		t.Fatal("link-only edit changed the compile ID")
	}
	b.useCache(link, b.linkActionID(link), "", false)
	second := explainState.records["link example/app"]
	got := strings.Join(explainCompare(explainTestTrace(first), explainTestTrace(second)), "\n")
	if strings.Contains(got, "sentinel446") || !strings.Contains(got, "first changed group flags") {
		t.Fatalf("link flags misreported: %q", got)
	}
}

func TestExplainGroupDigestsOmitRawInputs(t *testing.T) {
	testenv.MustHaveGoBuild(t)
	if os.Getenv("GO_TEST_LOGOS_CACHE_CHILD") != "1" {
		t.Setenv("GODEBUG", "")
		runCacheReasonChild(t, "^TestExplainGroupDigestsOmitRawInputs$")
		return
	}
	const secret = "sentinel446"
	dir := filepath.Join(t.TempDir(), secret)
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package p // "+secret), 0600); err != nil {
		t.Fatal(err)
	}
	p := &load.Package{Dir: dir, ImportPath: "_/" + secret, GoFiles: []string{"main.go"}}
	p.Internal.Gcflags = []string{"-" + secret + "=1"}
	b := NewBuilder(t.TempDir(), nil)
	defer b.Close()
	check := &Action{Mode: "check cache", Package: p}
	plain, _, _, _, _, err := b.buildActionID(check)
	if err != nil {
		t.Fatal(err)
	}
	explainState.file = filepath.Join(dir, "trace")
	trace := func() explainTrace {
		t.Helper()
		id, _, _, _, _, err := b.buildActionID(check)
		if err != nil {
			t.Fatal(err)
		}
		a := &Action{Mode: "build", Package: p}
		b.useCache(a, id, "", false)
		explainFlush()
		data, err := os.ReadFile(explainState.file)
		if err != nil || bytes.Contains(data, []byte(secret)) {
			t.Fatalf("private input in trace or unreadable output: %s, %v", data, err)
		}
		tr, err := readExplainTrace(explainState.file)
		if err != nil || len(tr.Records) != 1 {
			t.Fatalf("reading trace: %+v, %v", tr, err)
		}
		return tr
	}
	first := trace()
	if first.Records[0].Action != buildid.HashToString(plain) {
		t.Fatal("tracing changed the action ID")
	}
	p.Internal.Gcflags[0] = "-" + secret + "=2"
	second := trace()
	forward := strings.Join(explainCompare(first, second), "\n")
	if strings.Contains(forward, secret) || !strings.Contains(forward, "first changed group flags") {
		t.Fatalf("flag edit: %q", forward)
	}
	p.Internal.Gcflags[0] = "-" + secret + "=1"
	back := trace()
	if got := explainCompare(first, back); len(got) != 1 || !strings.Contains(got[0], "unchanged") {
		t.Fatalf("restoring flags did not restore the action: %q", got)
	}
}

func TestExplainReadRejectsPrivateKeys(t *testing.T) {
	const secret = "sentinel446"
	file := filepath.Join(t.TempDir(), secret)
	for _, key := range []string{"build /tmp/" + secret, "build _/" + secret, `link C:\` + secret, "build p\n-" + secret} {
		r := explainTestRecord(key, buildid.HashToString(cache.ActionID{}), outcomeHit, nil)
		data, err := json.Marshal(explainTestTrace(r))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, data, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := readExplainTrace(file); err == nil || strings.Contains(err.Error(), secret) {
			t.Fatalf("unsafe trace key accepted or echoed: %v", err)
		}
	}
}

func TestExplainReadRejectsUnknownMembers(t *testing.T) {
	file := filepath.Join(t.TempDir(), "trace.json")
	data := `{"version":"` + explainCacheVersion + `","records":[],"path":"/home/x"}`
	if err := os.WriteFile(file, []byte(data), 0o666); err != nil {
		t.Fatal(err)
	}
	if _, err := readExplainTrace(file); err == nil {
		t.Fatal("readExplainTrace accepted a trace with a raw path member")
	}
}
