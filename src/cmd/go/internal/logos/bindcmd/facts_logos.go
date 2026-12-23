// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package bindcmd

import (
	"bytes"
	"cmp"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
)

const (
	arMagic      = "!<arch>\n"
	arHeaderSize = 60
	factsMember  = "__.LOGOS"
)

type unionMemberRecord struct {
	index  int
	member string
}

// logosPkgFacts holds the subset of __.LOGOS metadata used by logos bind to
// project LoGOs closed unions, bare *T? options, and non-nil *T pointers.
type logosPkgFacts struct {
	isLogos    bool
	unions     map[string][]string
	opts       map[string]map[string]bool
	bareUnions map[string]bool
}

func readLogosFacts(archivePath string) (*logosPkgFacts, error) {
	if archivePath == "" {
		return &logosPkgFacts{}, nil
	}
	data, err := os.ReadFile(archivePath)
	if err != nil {
		return nil, err
	}
	member, ok, err := extractArchiveMember(data, factsMember)
	if err != nil || !ok {
		return &logosPkgFacts{}, err
	}
	return parseLogosFacts(member)
}

func extractArchiveMember(data []byte, want string) ([]byte, bool, error) {
	if !bytes.HasPrefix(data, []byte(arMagic)) {
		return nil, false, nil
	}
	rest := data[len(arMagic):]
	for len(rest) >= arHeaderSize {
		hdr := rest[:arHeaderSize]
		if hdr[58] != '`' || hdr[59] != '\n' {
			return nil, false, fmt.Errorf("corrupt archive header")
		}
		name := strings.TrimRight(string(hdr[:16]), " ")
		name = strings.TrimSuffix(name, "/")
		sizeText := strings.TrimSpace(string(hdr[48:58]))
		size, err := strconv.ParseInt(sizeText, 10, 64)
		if err != nil || size < 0 {
			return nil, false, fmt.Errorf("invalid archive member size %q", sizeText)
		}
		rest = rest[arHeaderSize:]
		if int64(len(rest)) < size {
			return nil, false, fmt.Errorf("truncated archive member %s", name)
		}
		body := rest[:size]
		if strings.HasPrefix(name, "#1/") {
			extLen, err := strconv.Atoi(strings.TrimPrefix(name, "#1/"))
			if err == nil && extLen >= 0 && extLen <= len(body) {
				name = strings.TrimRight(string(body[:extLen]), "\x00")
				body = body[extLen:]
			}
		}
		if name == want {
			return body, true, nil
		}
		advance := size
		if advance%2 != 0 && int64(len(rest)) > advance {
			advance++
		}
		rest = rest[advance:]
	}
	return nil, false, nil
}

func parseLogosFacts(raw []byte, hasLogosSource ...bool) (*logosPkgFacts, error) {
	out := &logosPkgFacts{
		unions:     map[string][]string{},
		opts:       map[string]map[string]bool{},
		bareUnions: map[string]bool{},
	}
	if len(hasLogosSource) != 0 {
		out.isLogos = hasLogosSource[0]
	} else {
		out.isLogos = true
	}
	data := raw
	if nl := bytes.IndexByte(data, '\n'); nl >= 0 {
		if !strings.HasPrefix(string(data[:nl]), "logos-facts ") {
			return &logosPkgFacts{}, nil
		}
		data = data[nl+1:]
	}
	byUnion := map[string][]unionMemberRecord{}
	hasAnyFact := false
	langGo := false
	lineNum := 1
	for len(data) > 0 {
		nl := bytes.IndexByte(data, '\n')
		var line string
		if nl < 0 {
			line = string(data)
			data = nil
		} else {
			line = string(data[:nl])
			data = data[nl+1:]
		}
		lineNum++
		if line == "" || line[0] == '\x00' {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if bodyLen, hasBody, err := factPayloadLength(fields); err != nil {
			return nil, err
		} else if hasBody {
			hasAnyFact = true
			if bodyLen < 0 || bodyLen > len(data) {
				return nil, fmt.Errorf("corrupt __.LOGOS payload on line %d", lineNum)
			}
			data = data[bodyLen:]
			if len(data) > 0 && data[0] == '\n' {
				data = data[1:]
			}
			continue
		}

		switch fields[0] {
		case "lang":
			hasAnyFact = true
			if len(fields) >= 2 && fields[1] == "go" {
				langGo = true
			}
		case "opt":
			hasAnyFact = true
			if len(fields) >= 3 {
				m := out.opts[fields[1]]
				if m == nil {
					m = map[string]bool{}
					out.opts[fields[1]] = m
				}
				m[fields[2]] = true
			}
		case "unionbare":
			hasAnyFact = true
			if len(fields) >= 2 {
				out.bareUnions[fields[1]] = true
			}
		case "unionmember":
			hasAnyFact = true
			if len(fields) >= 4 {
				idx, err := strconv.Atoi(fields[2])
				if err != nil {
					return nil, fmt.Errorf("invalid unionmember index %q", fields[2])
				}
				byUnion[fields[1]] = append(byUnion[fields[1]], unionMemberRecord{index: idx, member: fields[3]})
			}
		}
	}
	if hasAnyFact && !langGo {
		out.isLogos = true
	}
	if langGo {
		out.isLogos = false
	}
	if !out.isLogos {
		out.unions = nil
		out.opts = nil
		out.bareUnions = nil
		return out, nil
	}
	for name, members := range byUnion {
		slices.SortFunc(members, func(a, b unionMemberRecord) int {
			return cmp.Compare(a.index, b.index)
		})
		list := make([]string, 0, len(members))
		for _, m := range members {
			list = append(list, m.member)
		}
		out.unions[name] = list
	}
	return out, nil
}

func factPayloadLength(fields []string) (int, bool, error) {
	switch fields[0] {
	case "constfn", "constmap":
		if len(fields) >= 3 {
			n, err := strconv.Atoi(fields[2])
			return n, true, err
		}
	case "default", "jsonkey":
		if len(fields) >= 4 {
			n, err := strconv.Atoi(fields[3])
			return n, true, err
		}
	}
	return 0, false, nil
}

func (f *logosPkgFacts) hasOpt(object, path string) bool {
	if f == nil || !f.isLogos {
		return false
	}
	return f.opts[object][path]
}
