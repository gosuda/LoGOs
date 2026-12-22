// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lsp

import (
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"internal/logosfile"
	"internal/syslist"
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
	if u.User != nil || !strings.HasPrefix(u.Path, "/") || strings.ContainsAny(uri, "?#\\") || strings.Contains(u.Path, "\x00") || (runtime.GOOS == "windows" && strings.Contains(u.Path, "\\")) || strings.Contains(strings.ToLower(u.RawPath), "%2f") {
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

func lowerDrivePath(path string) string {
	if runtime.GOOS == "windows" {
		if vol := filepath.VolumeName(path); len(vol) == 2 && vol[1] == ':' {
			return strings.ToLower(vol) + path[len(vol):]
		}
	}
	return path
}

func pathURI(path string) string {
	p := filepath.ToSlash(canonicalPath(path))
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return (&url.URL{Scheme: "file", Path: p}).String()
}

// Keep overlays in the source package for gopls, but give them a private
// namespace for this session. apply also checks disk and open documents.
var virtualPrefix = sync.OnceValue(func() string { return "logos_" + rand.Text() + "_" })

func virtualPath(src string) string {
	src = canonicalPath(src)
	base := filepath.Base(src)
	stem := strings.TrimSuffix(base, filepath.Ext(base))

	// Mirror go/build's goodOSArchFile: only a known GOOS and/or GOARCH
	// after the first "_" constrains the file, and a trailing "_test"
	// token (on the part before the first ".") does not participate.
	// A name with no "_" such as "linux" is therefore unrestricted.
	platform := ""
	name, _, _ := strings.Cut(stem, ".")
	if i := strings.Index(name, "_"); i >= 0 {
		parts := strings.Split(name[i:], "_")
		if parts[len(parts)-1] == "test" {
			parts = parts[:len(parts)-1]
		}
		if n := len(parts); n >= 2 && syslist.KnownOS[parts[n-2]] && syslist.KnownArch[parts[n-1]] {
			platform = "_" + parts[n-2] + "_" + parts[n-1]
		} else if n >= 1 && (syslist.KnownOS[parts[n-1]] || syslist.KnownArch[parts[n-1]]) {
			platform = "_" + parts[n-1]
		}
	}

	suffix := platform + ".go"
	if strings.HasSuffix(stem, "_test") {
		suffix = platform + "_test.go"
	}
	return filepath.Join(filepath.Dir(src), fmt.Sprintf("%s%x%s", virtualPrefix(), sha256.Sum256([]byte(base)), suffix))
}

func isLogosPath(path string) bool {
	return logosfile.Is(path)
}

func isGoPath(path string) bool {
	return filepath.Ext(path) == ".go"
}
