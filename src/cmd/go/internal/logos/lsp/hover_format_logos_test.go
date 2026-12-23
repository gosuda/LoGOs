// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lsp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"cmd/go/internal/logos/hints"
)

const hoverBackendText = "backend: *p.User `name`"

type hoverFormatCase struct {
	name    string
	formats []string
	kind    string
	backend bool
	site    int
}

func TestProxyHoverFormats(t *testing.T) {
	const interp = "$\"é```{name}\""
	const src = "package p\nfunc f[T any](name string) {\n" +
		"_ = " + interp + "\n_ = get()?\nconst for i := range 2 { println(i) }\nconst switch T { case int: println(name) }\n}\n"
	var sites []hints.Site
	for _, s := range []struct{ kind, source, lowered string }{
		{hints.SiteInterp, interp, "\"é```\" + name"},
		{hints.SiteTry, "get()?", "v, _e := get()\nif _e != nil { return _e }"},
		{hints.SiteConstFor, "const for i := range 2 { println(i) }", "println(0)\nprintln(1)"},
		{hints.SiteConstSwitch, "const switch T { case int: println(name) }", "println(name)"},
	} {
		r := span(findPos(t, src, s.source, 0), len(utf16.Encode([]rune(s.source))))
		sites = append(sites, hints.Site{Kind: s.kind, Lowered: s.lowered, Range: hints.Range{
			Start: hints.Position(r.Start), End: hints.Position(r.End),
		}})
	}
	fixed := len("é```")
	sites[0].FixedBytes = &fixed
	report := toJSON(t, hints.Report{Version: "1.0", Package: "example.com/p", Files: []hints.File{{File: "p.lgo", Sites: sites}}})
	cases := []hoverFormatCase{
		{"plaintext", []string{"plaintext"}, "plaintext", true, 0},
		{"plaintextNull", []string{"plaintext"}, "plaintext", false, 0},
		{"markdown", []string{"markdown", "plaintext"}, "markdown", true, 0},
		{"markdownNull", []string{"markdown"}, "markdown", false, 0},
		{"unspecified", nil, "markdown", false, 0},
		{"stale", []string{"plaintext"}, "plaintext", true, 0},
	}
	for i := 1; i < len(sites); i++ {
		for _, kind := range []string{"plaintext", "markdown"} {
			cases = append(cases, hoverFormatCase{kind + "_" + sites[i].Kind, []string{kind}, kind, true, i})
		}
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var backend any
			if tc.backend {
				backend = map[string]any{"contents": hints.MarkupContent{Kind: tc.kind, Value: hoverBackendText}, "range": sites[tc.site].Range}
			}
			f, started, release := tc.fixture(t, src, report, backend)
			f.open("p/p.lgo", 1)
			uri := f.uri("p/p.lgo")
			if tc.name == "stale" {
				params := positionParams(uri, Position(sites[0].Range.Start))
				id := f.client.request(hints.MethodHover, params)
				select {
				case <-started:
				case <-time.After(waitLimit):
					t.Fatal("hover never requested the report")
				}
				f.client.notify("textDocument/didChange", map[string]any{
					"textDocument":   map[string]any{"uri": uri, "version": 2},
					"contentChanges": []any{map[string]any{"text": "// changed\n" + src}},
				})
				f.sync()
				close(release)
				sameJSON(t, "stale hover", f.client.await(hints.MethodHover, id).Result, backend)
				return
			}
			checked := sites
			if tc.backend {
				checked = sites[tc.site : tc.site+1]
			}
			for _, site := range checked {
				params := positionParams(uri, Position(site.Range.Start))
				raw := f.client.call(hints.MethodHover, params)
				tc.check(t, raw, site)
			}
			if tc.name == "plaintext" {
				f.open("q/q.go", 1)
				raw := f.client.call(hints.MethodHover, positionParams(f.uri("q/q.go"), Position{Line: 1, Character: 4}))
				sameJSON(t, "unrelated Go hover", raw, backend)
			}
		})
	}
}

func (tc hoverFormatCase) fixture(t *testing.T, src string, report json.RawMessage, backend any) (*fixture, <-chan struct{}, chan<- struct{}) {
	started, release := make(chan struct{}), make(chan struct{})
	f := newFixture(t, map[string]string{"p/p.lgo": src, "q/q.go": "package q\nvar name string\n"}, fixtureOptions{
		HoverFormats: tc.formats,
		Script: func(string) fakeScript {
			return fakeScript{Responses: map[string]json.RawMessage{hints.MethodHover: toJSON(t, backend)}}
		},
		Tune: func(_ *fixture, o *Options) {
			o.Hints = hints.Serve
			o.HintsJSON = func(ctx context.Context, _ string, _ map[string][]byte) (json.RawMessage, error) {
				if tc.name == "stale" {
					close(started)
					select {
					case <-release:
					case <-ctx.Done():
						return nil, ctx.Err()
					}
				}
				return report, nil
			}
		},
	})
	return f, started, release
}

func (tc hoverFormatCase) check(t *testing.T, raw json.RawMessage, site hints.Site) {
	t.Helper()
	var got hints.Hover
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	v := got.Contents.Value
	if got.Contents.Kind != tc.kind || got.Range == nil || *got.Range != site.Range || !strings.Contains(v, site.Lowered) {
		t.Errorf("%s: want %s preview of %q at %v, got %s", site.Kind, tc.kind, site.Lowered, site.Range, raw)
	}
	if site.Kind == hints.SiteInterp && !strings.Contains(v, "Fixed: 5B + dynamic") {
		t.Errorf("missing fixed UTF-8 byte count: %s", raw)
	}
	if tc.kind == "plaintext" {
		outside := strings.Replace(v, site.Lowered, "", 1)
		if strings.Contains(outside, "```") || strings.Contains(outside, "**Lowered**") {
			t.Errorf("Markdown in plaintext preview: %s", raw)
		}
	} else if site.Kind == hints.SiteInterp && !strings.Contains(v, "````go\n"+site.Lowered+"\n````") {
		t.Errorf("unsafe Markdown fence: %s", raw)
	}
	if tc.backend && !strings.Contains(v, hoverBackendText) {
		t.Errorf("lost backend text: %s", raw)
	}
}
