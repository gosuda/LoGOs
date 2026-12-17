// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package bindcmd

import (
	"bytes"
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"cmd/go/internal/load"
)

// Apple Required Reason API category identifiers for PrivacyInfo.xcprivacy.
const (
	PrivacyCatSystemBootTime = "NSPrivacyAccessedAPICategorySystemBootTime"
	PrivacyCatFileTimestamp  = "NSPrivacyAccessedAPICategoryFileTimestamp"
	PrivacyCatDiskSpace      = "NSPrivacyAccessedAPICategoryDiskSpace"
	PrivacyCatUserDefaults   = "NSPrivacyAccessedAPICategoryUserDefaults"
)

// IOSPrivacyEntry describes one NSPrivacyAccessedAPITypes entry in PrivacyInfo.xcprivacy.
type IOSPrivacyEntry struct {
	Category string
	Reasons  []string
}

// DetectIOSPrivacyReasons walks the explicit import graph rooted at target
// and returns the minimal Apple Required Reason API categories and reason codes,
// applying any user overrides from overrideSpec.
func DetectIOSPrivacyReasons(target *load.Package, allPkgs []*load.Package, overrideSpec string) ([]IOSPrivacyEntry, error) {
	byPath := make(map[string]*load.Package, len(allPkgs))
	for _, p := range allPkgs {
		if p != nil && p.ImportPath != "" {
			byPath[p.ImportPath] = p
		}
	}
	visited := make(map[string]bool)
	var walk func(p *load.Package)
	walk = func(p *load.Package) {
		if p == nil || visited[p.ImportPath] {
			return
		}
		visited[p.ImportPath] = true
		for _, imp := range p.Imports {
			if next, ok := byPath[imp]; ok {
				walk(next)
			} else {
				visited[imp] = true
			}
		}
	}
	walk(target)
	return DetectIOSPrivacyFromImports(slices.Sorted(maps.Keys(visited)), overrideSpec)
}

// DetectIOSPrivacyFromImports computes Required Reason API declarations from
// a list of reachable package import paths and an optional override specification
// ("Category=CODE1;CODE2,OtherCategory=none").
func DetectIOSPrivacyFromImports(reachableImports []string, overrideSpec string) ([]IOSPrivacyEntry, error) {
	categories := map[string][]string{
		// The Go runtime links mach_absolute_time / clock_gettime_nsec_np on iOS.
		PrivacyCatSystemBootTime: {"35F9.1"},
	}
	for _, imp := range reachableImports {
		switch imp {
		case "os", "io/fs", "path/filepath":
			if _, exists := categories[PrivacyCatFileTimestamp]; !exists {
				categories[PrivacyCatFileTimestamp] = []string{"C617.1"}
			}
		case "golang.org/x/sys/unix":
			if _, exists := categories[PrivacyCatDiskSpace]; !exists {
				categories[PrivacyCatDiskSpace] = []string{"E174.1"}
			}
		}
	}

	if strings.TrimSpace(overrideSpec) != "" {
		for _, item := range strings.Split(overrideSpec, ",") {
			item = strings.TrimSpace(item)
			if item == "" {
				continue
			}
			rawCat, rawCodes, ok := strings.Cut(item, "=")
			if !ok {
				return nil, fmt.Errorf("invalid -ios-privacy-reasons entry %q (want Category=CODE)", item)
			}
			cat, err := normalizePrivacyCategory(strings.TrimSpace(rawCat))
			if err != nil {
				return nil, err
			}
			rawCodes = strings.TrimSpace(rawCodes)
			if strings.EqualFold(rawCodes, "none") || rawCodes == "" {
				delete(categories, cat)
				continue
			}
			var codes []string
			for _, c := range strings.Split(rawCodes, ";") {
				c = strings.TrimSpace(c)
				if c != "" {
					codes = append(codes, c)
				}
			}
			if len(codes) == 0 {
				return nil, fmt.Errorf("empty reason code list for %s", cat)
			}
			slices.Sort(codes)
			categories[cat] = slices.Compact(codes)
		}
	}

	out := make([]IOSPrivacyEntry, 0, len(categories))
	for _, cat := range slices.Sorted(maps.Keys(categories)) {
		reasons := slices.Clone(categories[cat])
		slices.Sort(reasons)
		out = append(out, IOSPrivacyEntry{
			Category: cat,
			Reasons:  slices.Compact(reasons),
		})
	}
	slices.SortFunc(out, func(a, b IOSPrivacyEntry) int {
		return cmp.Compare(a.Category, b.Category)
	})
	return out, nil
}

func normalizePrivacyCategory(name string) (string, error) {
	switch name {
	case "SystemBootTime", PrivacyCatSystemBootTime:
		return PrivacyCatSystemBootTime, nil
	case "FileTimestamp", PrivacyCatFileTimestamp:
		return PrivacyCatFileTimestamp, nil
	case "DiskSpace", PrivacyCatDiskSpace:
		return PrivacyCatDiskSpace, nil
	case "UserDefaults", PrivacyCatUserDefaults:
		return PrivacyCatUserDefaults, nil
	default:
		if strings.HasPrefix(name, "NSPrivacyAccessedAPICategory") {
			return name, nil
		}
		return "", fmt.Errorf("unknown iOS privacy category %q", name)
	}
}

// RenderIOSPrivacyManifest renders entries as a deterministic Apple XML property list.
func RenderIOSPrivacyManifest(entries []IOSPrivacyEntry) []byte {
	var b bytes.Buffer
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>NSPrivacyTracking</key>
	<false/>
	<key>NSPrivacyTrackingDomains</key>
	<array/>
	<key>NSPrivacyCollectedDataTypes</key>
	<array/>
	<key>NSPrivacyAccessedAPITypes</key>
`)
	if len(entries) == 0 {
		b.WriteString("\t<array/>\n")
	} else {
		b.WriteString("\t<array>\n")
		for _, ent := range entries {
			b.WriteString("\t\t<dict>\n")
			b.WriteString("\t\t\t<key>NSPrivacyAccessedAPIType</key>\n")
			fmt.Fprintf(&b, "\t\t\t<string>%s</string>\n", xmlEscapePlist(ent.Category))
			b.WriteString("\t\t\t<key>NSPrivacyAccessedAPITypeReasons</key>\n")
			b.WriteString("\t\t\t<array>\n")
			for _, code := range ent.Reasons {
				fmt.Fprintf(&b, "\t\t\t\t<string>%s</string>\n", xmlEscapePlist(code))
			}
			b.WriteString("\t\t\t</array>\n")
			b.WriteString("\t\t</dict>\n")
		}
		b.WriteString("\t</array>\n")
	}
	b.WriteString("</dict>\n</plist>\n")
	return b.Bytes()
}

func xmlEscapePlist(s string) string {
	r := strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		`"`, "&quot;",
		"'", "&apos;",
	)
	return r.Replace(s)
}
