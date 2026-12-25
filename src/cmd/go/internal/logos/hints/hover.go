// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package hints

import (
	"fmt"
	"strings"
)

var siteTitle = map[string]string{
	SiteTry:          "?",
	SiteConstFor:     "const for",
	SiteConstSwitch:  "const switch",
	SiteInterp:       `$"..."`,
	SiteErrdefer:     "errdefer",
	SiteScopeDefer:   "scope defer",
	SiteCheckedDefer: "defer ...?",
	SiteGoGroup:      "go group",
	SiteCoalesce:     "??",
	SiteOptSelect:    "?.",
	SiteSwitchExpr:   "switch",
	SiteLambda:       "=>",
	SiteSpread:       "..",
	SiteYield:        "yield",
}

func HoverAt(r *Report, file string, pos Position) *Hover {
	return hoverAt(r, file, pos, false)
}

func hoverAt(r *Report, file string, pos Position, plaintext bool) *Hover {
	f := r.file(file)
	if f == nil {
		return nil
	}
	var best *Site
	for i := range f.Sites {
		s := &f.Sites[i]
		if !s.Range.holds(pos) {
			continue
		}
		if best == nil || best.Range.Start.before(s.Range.Start) || (s.Range.Start == best.Range.Start && s.Range.End.before(best.Range.End)) {
			best = s
		}
	}
	if best == nil {
		return nil
	}
	return &Hover{
		Contents: hoverContent(best, plaintext),
		Range:    &best.Range,
	}
}

func hoverContent(s *Site, plaintext bool) MarkupContent {
	var b strings.Builder
	if plaintext {
		fmt.Fprintf(&b, "Lowered %s\n\n", siteTitle[s.Kind])
	} else {
		fmt.Fprintf(&b, "**Lowered** `%s`\n\n", siteTitle[s.Kind])
	}
	if s.FixedBytes != nil {
		fmt.Fprintf(&b, "Fixed: %dB + dynamic\n\n", *s.FixedBytes)
	}
	if plaintext {
		b.WriteString(s.Lowered)
		return MarkupContent{Kind: "plaintext", Value: b.String()}
	}
	fence := "```"
	for strings.Contains(s.Lowered, fence) {
		fence += "`"
	}
	b.WriteString(fence + "go\n" + s.Lowered + "\n" + fence)
	return MarkupContent{Kind: "markdown", Value: b.String()}
}
