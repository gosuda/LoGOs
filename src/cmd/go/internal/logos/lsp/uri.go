// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lsp

import (
	"fmt"
	"internal/logosfile"
	"net/url"
	"path/filepath"
	"runtime"
	"strings"
)

func uriPath(uri string) (string, error) {
	u, err := url.Parse(uri)
	if err != nil {
		return "", err
	}
	if u.Scheme != "file" {
		return "", fmt.Errorf("%q is not a file URI", uri)
	}
	if u.Host != "" && !strings.EqualFold(u.Host, "localhost") {
		return "", fmt.Errorf("%q is not a local file URI", uri)
	}
	if u.User != nil || !strings.HasPrefix(u.Path, "/") || strings.ContainsAny(uri, "?#") || strings.ContainsAny(u.Path, "\\\x00") || strings.Contains(strings.ToLower(u.RawPath), "%2f") {
		return "", fmt.Errorf("%q is not an unambiguous file URI", uri)
	}
	p := u.Path
	if runtime.GOOS == "windows" && len(p) >= 3 && p[0] == '/' && p[2] == ':' {
		p = p[1:]
	}
	return canonicalPath(filepath.FromSlash(p)), nil
}

func canonicalPath(path string) string {
	if path == "" {
		return ""
	}
	p := filepath.Clean(path)
	if runtime.GOOS == "windows" {
		vol := filepath.VolumeName(p)
		if len(vol) == 2 && vol[1] == ':' && vol[0] >= 'a' && vol[0] <= 'z' {
			p = strings.ToUpper(vol) + p[len(vol):]
		}
	}
	return p
}

func pathURI(path string) string {
	p := filepath.ToSlash(canonicalPath(path))
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return (&url.URL{Scheme: "file", Path: p}).String()
}

func virtualPath(src string) string {
	src = canonicalPath(src)
	base := filepath.Base(src)
	return filepath.Join(filepath.Dir(src), strings.TrimSuffix(base, filepath.Ext(base))+".go")
}

func isLogosPath(path string) bool {
	return logosfile.Is(path)
}

func isGoPath(path string) bool {
	return filepath.Ext(path) == ".go"
}
