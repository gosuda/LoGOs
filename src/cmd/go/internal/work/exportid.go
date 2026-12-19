// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package work

import (
	"bytes"
	"crypto/sha256"
	"io"
	"os"
	"strconv"
	"strings"

	"cmd/go/internal/cfg"
	"cmd/internal/buildid"
)

const (
	arMagic      = "!<arch>\n"
	arHeaderSize = 60
	pkgdefName   = "__.PKGDEF"
)

// compileInputID returns the content identity that downstream compile actions
// should depend on. When available for a gc build artifact, it returns the
// hash of the complete compiler export data (__.PKGDEF, excluding the per-build
// `build id "..."` header line) so private implementation edits do not
// invalidate importers. Otherwise it falls back conservatively to
// contentID(a.buildID).
func (a *Action) compileInputID() string {
	if cfg.BuildToolchainName == "gc" && a.exportID != "" {
		return "export:" + a.exportID
	}
	return contentID(a.buildID)
}

// readArchiveExportID computes a content ID over the complete __.PKGDEF member
// of a Go archive, excluding the `build id "..."` line in the text header
// before the export data section marker ($$ or $$B). That header line records
// the package's own actionID/contentID, which changes on private edits even
// when the compiler export bytes are identical.
//
// It returns ("", false) if the file is missing, not a Go archive, does not
// contain __.PKGDEF as a readable member, or is truncated, allowing callers to
// fall back conservatively to the full object contentID.
func readArchiveExportID(path string) (string, bool) {
	if path == "" || cfg.BuildToolchainName != "gc" {
		return "", false
	}
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer f.Close()

	var magic [len(arMagic)]byte
	if _, err := io.ReadFull(f, magic[:]); err != nil || string(magic[:]) != arMagic {
		return "", false
	}

	var hdr [arHeaderSize]byte
	if _, err := io.ReadFull(f, hdr[:]); err != nil {
		return "", false
	}
	if hdr[58] != '`' || hdr[59] != '\n' {
		return "", false
	}
	name := strings.TrimSpace(string(hdr[:16]))
	name = strings.TrimSuffix(name, "/")
	if name != pkgdefName {
		return "", false
	}
	sizeStr := strings.TrimSpace(string(hdr[48:58]))
	size, err := strconv.ParseInt(sizeStr, 10, 64)
	if err != nil || size <= 0 {
		return "", false
	}

	data := make([]byte, size)
	if _, err := io.ReadFull(f, data); err != nil {
		return "", false
	}

	h := sha256.New()
	hashPkgdefWithoutBuildID(h, data)
	var sum [sha256.Size]byte
	h.Sum(sum[:0])
	return buildid.HashToString(sum), true
}

// hashPkgdefWithoutBuildID writes data into h while omitting `build id "..."`
// lines that appear in the text header preceding the export section marker
// ("\n$$").
func hashPkgdefWithoutBuildID(h io.Writer, data []byte) {
	headerEnd := len(data)
	if idx := bytes.Index(data, []byte("\n$$")); idx >= 0 {
		headerEnd = idx + 1 // keep the leading '\n' with the body
	}
	header := data[:headerEnd]
	body := data[headerEnd:]

	for len(header) > 0 {
		var line []byte
		if nl := bytes.IndexByte(header, '\n'); nl >= 0 {
			line = header[:nl+1]
			header = header[nl+1:]
		} else {
			line = header
			header = nil
		}
		if bytes.HasPrefix(line, []byte("build id ")) {
			continue
		}
		_, _ = h.Write(line)
	}
	_, _ = h.Write(body)
}
