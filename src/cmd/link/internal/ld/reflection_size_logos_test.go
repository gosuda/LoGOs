// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ld

import (
	"bytes"
	"internal/testenv"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

type reflectionLookup struct {
	name string
	live []string
}

func TestDeadcodeSize(t *testing.T) {
	testenv.MustHaveGoBuild(t)
	testenv.MustHaveExec(t)
	t.Parallel()

	dir := t.TempDir()
	for _, file := range []string{"deadcode_size.go", "deadcode_size_literal.go", "deadcode_size_const.go", "deadcode_size_reflect.go", "deadcode_size_index.go", "deadcode_size_methods.go"} {
		src, err := os.ReadFile(filepath.Join("testdata", "deadcode", file))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, file), src, 0666); err != nil {
			t.Fatal(err)
		}
	}

	literal := reflectionLookup{"literal", []string{"Alpha"}}
	variants := []reflectionLookup{
		literal,
		{"const", []string{"Alpha", "Beta"}},
		{"methods", []string{"Alpha"}},
		{"reflect", []string{"Alpha", "Beta", "Gamma"}},
		{"index", []string{"Alpha", "Beta", "Gamma"}},
	}
	const extra = 128 << 10
	const segmentAlignment = 64 << 10
	measure := func(growth int) map[string]int {
		fixture := writeReflectionPayloads(t, dir, growth)
		for _, name := range []string{"Alpha", "Beta", "Gamma", "hidden"} {
			if len(fixture.payloads[name]) != reflectionMarkerSize+growth {
				t.Fatalf("growth %d: %s payload is %d bytes, want %d", growth, name, len(fixture.payloads[name]), reflectionMarkerSize+growth)
			}
		}
		sizes := make(map[string]int)
		for _, v := range variants {
			if growth != 0 {
				fixture.checkSymbols(t, v)
			}
			sizes[v.name] = fixture.strippedSize(t, v)
		}
		return sizes
	}
	markers := measure(0)
	full := measure(extra)
	for _, v := range variants[1:] {
		lookupOverhead := markers[v.name] - markers[literal.name]
		delta := full[v.name] - full[literal.name]
		got := delta - lookupOverhead
		want := (len(v.live) - len(literal.live)) * extra
		t.Logf("%s size: raw delta=%d lookup overhead=%d normalized delta=%d", v.name, delta, lookupOverhead, got)
		if got < want-segmentAlignment || got > want+segmentAlignment {
			t.Errorf("%s vs literal: stripped delta %d minus lookup overhead %d = %d, want %d ± %d", v.name, delta, lookupOverhead, got, want, segmentAlignment)
		}
	}
}

type reflectionSizeFixture struct {
	dir      string
	gcflags  string
	payloads map[string][]byte
}

const reflectionMarkerSize = 32

func writeReflectionPayloads(t *testing.T, dir string, growth int) reflectionSizeFixture {
	t.Helper()
	payloads := make(map[string][]byte)
	for i, name := range []string{"Alpha", "Beta", "Gamma", "hidden"} {
		n := reflectionMarkerSize + growth
		payload := make([]byte, n)
		rand.NewChaCha8([32]byte{byte(i)}).Read(payload)
		if err := os.WriteFile(filepath.Join(dir, name+".bin"), payload, 0666); err != nil {
			t.Fatal(err)
		}
		payloads[name] = payload
	}
	return reflectionSizeFixture{dir: dir, payloads: payloads}
}

func runReflectionCommand(t *testing.T, tool string, args ...string) []byte {
	t.Helper()
	cmd := testenv.Command(t, tool, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %v:\n%s", cmd.Args, err, out)
	}
	return out
}

func (f reflectionSizeFixture) build(t *testing.T, v reflectionLookup, flags string) (string, []byte) {
	t.Helper()
	exe := filepath.Join(f.dir, v.name+".exe")
	args := []string{"build", "-trimpath", "-ldflags=" + flags, "-o", exe}
	if f.gcflags != "" {
		args = append(args, "-gcflags="+f.gcflags)
	}
	args = append(args, filepath.Join(f.dir, "deadcode_size.go"), filepath.Join(f.dir, "deadcode_size_"+v.name+".go"))
	out := runReflectionCommand(t, testenv.GoToolPath(t), args...)
	for _, name := range v.live {
		got := runReflectionCommand(t, exe, name)
		if want := f.payloads[name]; !bytes.Equal(got, want) {
			t.Errorf("%s %s: wrong payload for %s, got %d bytes, want %d", v.name, flags, name, len(got), len(want))
		}
	}
	return exe, out
}

func reflectionDumpdepEdge(dumpdep []byte, src, dst string) bool {
	for line := range bytes.Lines(dumpdep) {
		left, right, ok := bytes.Cut(line, []byte(" -> "))
		if !ok {
			continue
		}
		left, _, _ = bytes.Cut(left, []byte(" <"))
		right, _, _ = bytes.Cut(right, []byte(" <"))
		left = bytes.TrimSpace(left)
		right = bytes.TrimSpace(right)
		if src != "" && string(left) != src {
			continue
		}
		if string(right) != dst {
			continue
		}
		return true
	}
	return false
}

func reflectionPayloadDependency(dumpdep []byte, method, payload string) bool {
	if reflectionDumpdepEdge(dumpdep, method, payload) {
		return true
	}
	toc := "TOC." + payload
	return reflectionDumpdepEdge(dumpdep, method, toc) &&
		reflectionDumpdepEdge(dumpdep, toc, payload)
}

func (f reflectionSizeFixture) checkSymbols(t *testing.T, v reflectionLookup) {
	t.Helper()
	exe, deps := f.build(t, v, "-dumpdep")
	nm := runReflectionCommand(t, testenv.GoToolPath(t), "tool", "nm", exe)
	for name := range f.payloads {
		want := slices.Contains(v.live, name)
		method, payload := "main.Target."+name, "main."+name+"Payload"
		for _, sym := range []string{method, payload} {
			if got := bytes.Contains(nm, []byte(" "+sym+"\n")); got != want {
				t.Errorf("%s: nm lists %s = %t, want %t", v.name, sym, got, want)
			}
			if got := reflectionDumpdepEdge(deps, "", sym); got != want {
				t.Errorf("%s: -dumpdep reaches %s = %t, want %t", v.name, sym, got, want)
			}
		}
		if want && !reflectionPayloadDependency(deps, method, payload) {
			t.Errorf("%s: missing -dumpdep edge %s -> %s", v.name, method, payload)
		}
	}
}

func TestReflectionPayloadDependency(t *testing.T) {
	const method = "main.Target.Alpha"
	const payload = "main.AlphaPayload"
	const toc = "TOC.main.AlphaPayload"
	tests := []struct {
		name    string
		dumpdep string
		want    bool
	}{
		{
			name:    "direct edge",
			dumpdep: "\n" + method + " -> " + payload + "\n",
			want:    true,
		},
		{
			name: "two edges via TOC.main.AlphaPayload",
			dumpdep: "\n" + method + " -> " + toc + "\n" +
				toc + " -> " + payload + "\n",
			want: true,
		},
		{
			name:    "missing second hop",
			dumpdep: "\n" + method + " -> " + toc + "\n",
			want:    false,
		},
		{
			name: "wrong payload after TOC.main.AlphaPayload",
			dumpdep: "\n" + method + " -> " + toc + "\n" +
				toc + " -> main.BetaPayload\n",
			want: false,
		},
		{
			name: "unrelated method via TOC.main.AlphaPayload",
			dumpdep: "\nmain.Target.Beta -> " + toc + "\n" +
				toc + " -> " + payload + "\n",
			want: false,
		},
		{
			name: "same-name substring method",
			dumpdep: "\nmain.Target.AlphaExtra -> " + toc + "\n" +
				toc + " -> " + payload + "\n",
			want: false,
		},
		{
			name: "same-name substring payload",
			dumpdep: "\n" + method + " -> " + toc + "\n" +
				toc + " -> main.AlphaPayloadExtra\n",
			want: false,
		},
		{
			name: "two edges via unrelated .TOC.main.AlphaPayload anchor",
			dumpdep: "\n" + method + " -> .TOC.main.AlphaPayload\n" +
				".TOC.main.AlphaPayload -> " + payload + "\n",
			want: false,
		},
		{
			name: "two edges via TOC.main.BetaPayload anchor",
			dumpdep: "\n" + method + " -> TOC.main.BetaPayload\n" +
				"TOC.main.BetaPayload -> " + payload + "\n",
			want: false,
		},
	}
	for _, tc := range tests {
		if got := reflectionPayloadDependency([]byte(tc.dumpdep), method, payload); got != tc.want {
			t.Errorf("%s: reflectionPayloadDependency(%q) = %t, want %t", tc.name, tc.dumpdep, got, tc.want)
		}
	}
}

func TestReflectionDumpdepWildcard(t *testing.T) {
	tests := []struct {
		name    string
		dumpdep string
		want    bool
	}{
		{
			name:    "wildcard_flagged",
			dumpdep: "\nmain.Target.Beta <ReflectMethod> -> main.AlphaPayload <UsedInIface>\n",
			want:    true,
		},
		{
			name:    "wildcard_longer",
			dumpdep: "\nmain.Target.Beta <ReflectMethod> -> main.AlphaPayloadExtra <UsedInIface>\n",
			want:    false,
		},
	}
	for _, tc := range tests {
		if got := reflectionDumpdepEdge([]byte(tc.dumpdep), "", "main.AlphaPayload"); got != tc.want {
			t.Errorf("%s: reflectionDumpdepEdge(%q, %q, %q) = %t, want %t", tc.name, tc.dumpdep, "", "main.AlphaPayload", got, tc.want)
		}
	}
}

func (f reflectionSizeFixture) strippedSize(t *testing.T, v reflectionLookup) int {
	t.Helper()
	exe, _ := f.build(t, v, "-s -w")
	bin, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	for name, payload := range f.payloads {
		want := slices.Contains(v.live, name)
		if got := bytes.Contains(bin, payload[:reflectionMarkerSize]); got != want {
			t.Errorf("%s: stripped marker for %s (%d bytes) = %t, want %t", v.name, name, len(payload), got, want)
		}
	}
	return len(bin)
}
