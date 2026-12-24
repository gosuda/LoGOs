// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package bindcmd

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	privacyCatSystemBootTime  = "NSPrivacyAccessedAPICategorySystemBootTime"
	privacyCatFileTimestamp   = "NSPrivacyAccessedAPICategoryFileTimestamp"
	privacyCatDiskSpace       = "NSPrivacyAccessedAPICategoryDiskSpace"
	privacyCatUserDefaults    = "NSPrivacyAccessedAPICategoryUserDefaults"
	privacyCatActiveKeyboards = "NSPrivacyAccessedAPICategoryActiveKeyboards"
)

var knownPrivacyCategories = map[string]string{
	"SystemBootTime":          privacyCatSystemBootTime,
	privacyCatSystemBootTime:  privacyCatSystemBootTime,
	"FileTimestamp":           privacyCatFileTimestamp,
	privacyCatFileTimestamp:   privacyCatFileTimestamp,
	"DiskSpace":               privacyCatDiskSpace,
	privacyCatDiskSpace:       privacyCatDiskSpace,
	"UserDefaults":            privacyCatUserDefaults,
	privacyCatUserDefaults:    privacyCatUserDefaults,
	"ActiveKeyboards":         privacyCatActiveKeyboards,
	privacyCatActiveKeyboards: privacyCatActiveKeyboards,
}

func (p *preparedPlan) iosPrivacyEnabled() bool {
	return p == nil || p.cfg == nil || !p.cfg.noIOSPrivacy
}

func canonicalPrivacyCategory(raw string) (string, error) {
	key := strings.TrimSpace(raw)
	if cat, ok := knownPrivacyCategories[key]; ok {
		return cat, nil
	}
	return "", fmt.Errorf("unknown iOS privacy category %q", raw)
}

// resolveIOSPrivacyCategories merges reachability-inferred Required Reason API
// categories with caller -ios-privacy and -ios-privacy-reasons overrides.
//
// Override syntax: "Category=CODE1;CODE2,OtherCategory=none".
func resolveIOSPrivacyCategories(enabled bool, overrideSpec string, inferred []privacyCategory) ([]privacyCategory, error) {
	if !enabled {
		if strings.TrimSpace(overrideSpec) != "" {
			if _, err := parseIOSPrivacyOverrides(overrideSpec); err != nil {
				return nil, err
			}
		}
		return nil, nil
	}

	byType := map[string][]string{}
	for _, cat := range inferred {
		for _, r := range cat.allReasons() {
			if !slices.Contains(byType[cat.apiType], r) {
				byType[cat.apiType] = append(byType[cat.apiType], r)
			}
		}
	}

	overrides, err := parseIOSPrivacyOverrides(overrideSpec)
	if err != nil {
		return nil, err
	}
	for _, ov := range overrides {
		if len(ov.reasons) == 0 {
			delete(byType, ov.apiType)
			continue
		}
		byType[ov.apiType] = slices.Clone(ov.reasons)
	}

	var out []privacyCategory
	for _, apiType := range slices.Sorted(maps.Keys(byType)) {
		reasons := byType[apiType]
		if len(reasons) == 0 {
			continue
		}
		slices.Sort(reasons)
		reasons = slices.Compact(reasons)
		out = append(out, privacyCategory{
			apiType:      apiType,
			reason:       reasons[0],
			extraReasons: reasons[1:],
		})
	}
	return out, nil
}

type privacyOverride struct {
	apiType string
	reasons []string
}

func parseIOSPrivacyOverrides(spec string) ([]privacyOverride, error) {
	trimmed := strings.TrimSpace(spec)
	if trimmed == "" {
		return nil, nil
	}
	var out []privacyOverride
	for item := range strings.SplitSeq(trimmed, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		rawCat, rawCodes, ok := strings.Cut(item, "=")
		if !ok {
			return nil, fmt.Errorf("invalid -ios-privacy-reasons entry %q; expected Category=CODE1;CODE2 or Category=none", item)
		}
		cat, err := canonicalPrivacyCategory(rawCat)
		if err != nil {
			return nil, err
		}
		rawCodes = strings.TrimSpace(rawCodes)
		if rawCodes == "" {
			return nil, fmt.Errorf("empty reason list for iOS privacy category %q", rawCat)
		}
		if strings.EqualFold(rawCodes, "none") {
			out = append(out, privacyOverride{apiType: cat})
			continue
		}
		var codes []string
		for code := range strings.SplitSeq(rawCodes, ";") {
			code = strings.TrimSpace(code)
			if !validPrivacyReasonCode(code) {
				return nil, fmt.Errorf("invalid iOS privacy reason code %q for %s", code, cat)
			}
			if !slices.Contains(codes, code) {
				codes = append(codes, code)
			}
		}
		if len(codes) == 0 {
			return nil, fmt.Errorf("empty reason list for iOS privacy category %q", rawCat)
		}
		out = append(out, privacyOverride{apiType: cat, reasons: codes})
	}
	return out, nil
}

func validPrivacyReasonCode(code string) bool {
	if len(code) < 4 || len(code) > 12 {
		return false
	}
	dot := strings.IndexByte(code, '.')
	if dot <= 0 || dot == len(code)-1 {
		return false
	}
	for i := range len(code) {
		c := code[i]
		if i == dot {
			continue
		}
		isUpperHexOrAlpha := (c >= '0' && c <= '9') || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
		if !isUpperHexOrAlpha {
			return false
		}
	}
	return true
}

func packageReachesDiskSpaceAPI(p *listedPackage) bool {
	if p == nil {
		return false
	}
	if p.ImportPath == "golang.org/x/sys/unix" {
		return true
	}
	if p.Standard || p.Dir == "" {
		return false
	}
	for _, name := range p.GoFiles {
		data, err := os.ReadFile(filepath.Join(p.Dir, name))
		if err != nil {
			continue
		}
		if bytes.Contains(data, []byte("Statfs(")) || bytes.Contains(data, []byte("Fstatfs(")) {
			return true
		}
	}
	return false
}
