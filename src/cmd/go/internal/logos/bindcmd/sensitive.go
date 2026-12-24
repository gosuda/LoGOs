// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package bindcmd

import (
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// sensitiveSet records types and functions/methods annotated with
// //logos:sensitive in a package's .go and .lgo source files.
type sensitiveSet struct {
	types map[string]bool
	ops   map[string]bool
}

func (s *sensitiveSet) hasType(name string) bool {
	return s != nil && s.types[name]
}

func (s *sensitiveSet) hasOp(key string) bool {
	return s != nil && s.ops[key]
}

func scanSensitiveDirectives(dir string, files []string) (*sensitiveSet, error) {
	if dir == "" || len(files) == 0 {
		return nil, nil
	}
	out := &sensitiveSet{
		types: map[string]bool{},
		ops:   map[string]bool{},
	}
	for _, name := range files {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		scanSensitiveSource(string(data), out)
	}
	if len(out.types) == 0 && len(out.ops) == 0 {
		return nil, nil
	}
	return out, nil
}

func scanSensitiveSource(src string, out *sensitiveSet) {
	pendingSensitive := false
	inTypeBlock := false
	currentStruct := ""
	braceDepth := 0
	inBlockComment := false

	for rawLine := range strings.SplitSeq(src, "\n") {
		line := strings.TrimSpace(rawLine)
		if inBlockComment {
			if isSensitiveDirectiveLine(line) {
				pendingSensitive = true
			}
			if idx := strings.Index(line, "*/"); idx >= 0 {
				inBlockComment = false
				rest := strings.TrimSpace(line[idx+2:])
				if rest == "" {
					continue
				}
				line = rest
			} else {
				continue
			}
		}

		if line == "" {
			// Blank line breaks doc-comment attachment in Go/LoGOs.
			pendingSensitive = false
			continue
		}
		if strings.HasPrefix(line, "//") {
			if isSensitiveDirectiveLine(line) {
				pendingSensitive = true
			}
			continue
		}
		if strings.HasPrefix(line, "/*") {
			if isSensitiveDirectiveLine(line) {
				pendingSensitive = true
			}
			if idx := strings.Index(line, "*/"); idx >= 0 {
				rest := strings.TrimSpace(line[idx+2:])
				if rest == "" {
					continue
				}
				line = rest
			} else {
				inBlockComment = true
				continue
			}
		}

		codeLine := stripTrailingLineComment(line)

		if currentStruct != "" {
			if pendingSensitive {
				out.types[currentStruct] = true
				pendingSensitive = false
			}
			braceDepth += countBracesOutsideQuotes(codeLine)
			if braceDepth <= 0 {
				currentStruct = ""
				braceDepth = 0
			}
			continue
		}

		if inTypeBlock {
			if strings.HasPrefix(codeLine, ")") {
				inTypeBlock = false
				pendingSensitive = false
				continue
			}
			if name, isStructOpen := parseTypeSpecLine(codeLine); name != "" {
				if pendingSensitive {
					out.types[name] = true
					pendingSensitive = false
				}
				if isStructOpen {
					currentStruct = name
					braceDepth = countBracesOutsideQuotes(codeLine)
					if braceDepth <= 0 {
						currentStruct = ""
						braceDepth = 0
					}
				}
				continue
			}
			pendingSensitive = false
			continue
		}

		if afterType, ok := cutKeywordPrefix(codeLine, "type"); ok {
			if strings.HasPrefix(afterType, "(") {
				inTypeBlock = true
				// A directive on `type (` applies to the first spec only if directly attached,
				// so clear it to require explicit per-type annotation inside blocks.
				pendingSensitive = false
				continue
			}
			if name, isStructOpen := parseTypeSpecLine(afterType); name != "" {
				if pendingSensitive {
					out.types[name] = true
					pendingSensitive = false
				}
				if isStructOpen {
					currentStruct = name
					braceDepth = countBracesOutsideQuotes(codeLine)
					if braceDepth <= 0 {
						currentStruct = ""
						braceDepth = 0
					}
				}
				continue
			}
		}

		if afterFunc, ok := cutKeywordPrefix(codeLine, "func"); ok {
			if opKey := parseFuncDeclKey(afterFunc); opKey != "" && pendingSensitive {
				out.ops[opKey] = true
			}
			pendingSensitive = false
			continue
		}

		pendingSensitive = false
	}
}

func isSensitiveDirectiveLine(trimmed string) bool {
	s := strings.TrimSpace(trimmed)
	s = strings.TrimPrefix(s, "//")
	s = strings.TrimPrefix(s, "/*")
	s = strings.TrimSuffix(s, "*/")
	s = strings.TrimSpace(s)
	if s == "logos:sensitive" {
		return true
	}
	return strings.HasPrefix(s, "logos:sensitive ") || strings.HasPrefix(s, "logos:sensitive\t")
}

func cutKeywordPrefix(s, kw string) (string, bool) {
	if !strings.HasPrefix(s, kw) || len(s) <= len(kw) {
		return "", false
	}
	next := rune(s[len(kw)])
	if !unicode.IsSpace(next) && next != '(' {
		return "", false
	}
	return strings.TrimSpace(s[len(kw):]), true
}

func parseTypeSpecLine(spec string) (name string, isStructOpen bool) {
	ident, rest := scanLeadingIdent(spec)
	if ident == "" {
		return "", false
	}
	rest = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(rest), "="))
	if afterStruct, ok := cutKeywordPrefix(rest, "struct"); ok || rest == "struct{" {
		if strings.Contains(afterStruct, "{") || strings.Contains(rest, "{") {
			return ident, true
		}
	}
	return ident, false
}

func parseFuncDeclKey(afterFunc string) string {
	s := strings.TrimSpace(afterFunc)
	if strings.HasPrefix(s, "(") {
		closeIdx := strings.IndexByte(s, ')')
		if closeIdx <= 1 {
			return ""
		}
		recvSpec := strings.TrimSpace(s[1:closeIdx])
		recvType := extractReceiverTypeName(recvSpec)
		method, _ := scanLeadingIdent(strings.TrimSpace(s[closeIdx+1:]))
		if recvType == "" || method == "" {
			return ""
		}
		return recvType + "." + method
	}
	fn, _ := scanLeadingIdent(s)
	return fn
}

func extractReceiverTypeName(recvSpec string) string {
	// Receiver syntax is either `*Type`, `Type`, `r *Type`, or `r Type` (with optional `[T]` generics).
	fields := strings.Fields(recvSpec)
	if len(fields) == 0 {
		return ""
	}
	typePart := fields[len(fields)-1]
	typePart = strings.TrimPrefix(typePart, "*")
	if bracket := strings.IndexByte(typePart, '['); bracket >= 0 {
		typePart = typePart[:bracket]
	}
	ident, _ := scanLeadingIdent(typePart)
	return ident
}

func scanLeadingIdent(s string) (ident, rest string) {
	for i, r := range s {
		if i == 0 {
			if !unicode.IsLetter(r) && r != '_' {
				return "", s
			}
			continue
		}
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' {
			return s[:i], s[i:]
		}
	}
	return s, ""
}

func stripTrailingLineComment(line string) string {
	inQuote := byte(0)
	escaped := false
	for i := range len(line) {
		c := line[i]
		if inQuote != 0 {
			if inQuote != '`' && escaped {
				escaped = false
				continue
			}
			if inQuote != '`' && c == '\\' {
				escaped = true
				continue
			}
			if c == inQuote {
				inQuote = 0
			}
			continue
		}
		if c == '"' || c == '\'' || c == '`' {
			inQuote = c
			continue
		}
		if c == '/' && i+1 < len(line) && line[i+1] == '/' {
			return strings.TrimSpace(line[:i])
		}
	}
	return line
}

func countBracesOutsideQuotes(line string) int {
	delta := 0
	inQuote := byte(0)
	escaped := false
	for i := range len(line) {
		c := line[i]
		if inQuote != 0 {
			if inQuote != '`' && escaped {
				escaped = false
				continue
			}
			if inQuote != '`' && c == '\\' {
				escaped = true
				continue
			}
			if c == inQuote {
				inQuote = 0
			}
			continue
		}
		switch c {
		case '"', '\'', '`':
			inQuote = c
		case '{':
			delta++
		case '}':
			delta--
		}
	}
	return delta
}
