// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package work

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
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
	logosName    = "__.LOGOS"
)

// compileInputID returns the content identity that downstream compile actions
// should depend on. When available for a gc build artifact, it returns the
// hash of the complete compiler export data (__.PKGDEF, excluding the per-build
// `build id "..."` header line, plus any __.LOGOS member) so private
// implementation edits do not invalidate importers. Otherwise it falls back
// conservatively to contentID(a.buildID).
func (a *Action) compileInputID() string {
	if cfg.BuildToolchainName == "gc" && a.exportID != "" {
		return "export:" + a.exportID
	}
	return contentID(a.buildID)
}

// readArchiveExportID computes a content ID over the complete compiler export
// members of a Go archive: __.PKGDEF (excluding the `build id "..."` line in
// the text header before the export data section marker "\n$$") and any
// __.LOGOS member (which stores comptime templates and LoGOs compiler facts).
//
// Declared member sizes are validated against the remaining file length before
// reading or allocating. It returns ("", false) if the file is missing, not a
// Go archive, lacks a readable __.PKGDEF first member, or is malformed or
// truncated, allowing callers to fall back conservatively to contentID.
func readArchiveExportID(path string) (string, bool) {
	if path == "" || cfg.BuildToolchainName != "gc" {
		return "", false
	}
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return "", false
	}
	fileSize := info.Size()
	if fileSize < int64(len(arMagic)+arHeaderSize) {
		return "", false
	}

	var magic [len(arMagic)]byte
	if _, err := io.ReadFull(f, magic[:]); err != nil || string(magic[:]) != arMagic {
		return "", false
	}
	offset := int64(len(arMagic))

	name, size, ok := readArchiveMemberHeader(f, fileSize-offset)
	if !ok || name != pkgdefName || size <= 0 {
		return "", false
	}
	offset += arHeaderSize

	data := make([]byte, size)
	if _, err := io.ReadFull(f, data); err != nil {
		return "", false
	}
	offset += size

	h := sha256.New()
	hashPkgdefWithoutBuildID(h, data)

	if size%2 != 0 {
		if offset+1 > fileSize {
			return "", false
		}
		if _, err := f.Seek(1, io.SeekCurrent); err != nil {
			return "", false
		}
		offset++
	}

	// Scan remaining archive members so any __.LOGOS member (comptime templates
	// and LoGOs facts read by the compiler) is included in the compile input ID.
	for offset < fileSize {
		mname, msize, ok := readArchiveMemberHeader(f, fileSize-offset)
		if !ok {
			return "", false
		}
		offset += arHeaderSize
		if mname == logosName {
			var lenBuf [8]byte
			binary.BigEndian.PutUint64(lenBuf[:], uint64(msize))
			_, _ = h.Write([]byte("\n" + logosName + "\n"))
			_, _ = h.Write(lenBuf[:])
			if msize > 0 {
				if n, err := io.CopyN(h, f, msize); err != nil || n != msize {
					return "", false
				}
			}
		} else if msize > 0 {
			if _, err := f.Seek(msize, io.SeekCurrent); err != nil {
				return "", false
			}
		}
		offset += msize
		if msize%2 != 0 {
			if offset+1 > fileSize {
				return "", false
			}
			if _, err := f.Seek(1, io.SeekCurrent); err != nil {
				return "", false
			}
			offset++
		}
	}

	var sum [sha256.Size]byte
	h.Sum(sum[:0])
	return buildid.HashToString(sum), true
}

func readArchiveMemberHeader(r io.Reader, remaining int64) (string, int64, bool) {
	if remaining < arHeaderSize {
		return "", 0, false
	}
	var hdr [arHeaderSize]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return "", 0, false
	}
	if hdr[58] != '`' || hdr[59] != '\n' {
		return "", 0, false
	}
	name := strings.TrimSpace(string(hdr[:16]))
	name = strings.TrimSuffix(name, "/")
	sizeStr := strings.TrimSpace(string(hdr[48:58]))
	size, err := strconv.ParseInt(sizeStr, 10, 64)
	if err != nil || size < 0 || size > remaining-arHeaderSize {
		return "", 0, false
	}
	return name, size, true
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
