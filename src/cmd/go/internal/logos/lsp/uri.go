// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lsp

import (
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"internal/logosfile"
	"net/url"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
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
	return filepath.Clean(filepath.FromSlash(p)), nil
}

func pathURI(path string) string {
	p := filepath.ToSlash(path)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return (&url.URL{Scheme: "file", Path: p}).String()
}

// Keep overlays in the source package for gopls, but give them a private
// namespace for this session. apply also checks disk and open documents.
var virtualPrefix = sync.OnceValue(func() string { return "logos_" + rand.Text() + "_" })

func virtualPath(src string) string {
	base := filepath.Base(src)
	suffix := ".go"
	if strings.HasSuffix(strings.TrimSuffix(base, filepath.Ext(base)), "_test") {
		suffix = "_test.go"
	}
	return filepath.Join(filepath.Dir(src), fmt.Sprintf("%s%x%s", virtualPrefix(), sha256.Sum256([]byte(base)), suffix))
}

func isLogosPath(path string) bool {
	return logosfile.Is(path)
}

func isGoPath(path string) bool {
	return filepath.Ext(path) == ".go"
}
