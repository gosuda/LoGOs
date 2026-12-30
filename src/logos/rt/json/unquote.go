// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package json

import (
	"unicode"
	"unicode/utf8"
	"unsafe"
)

var simpleEscape = buildSimpleEscape()

func buildSimpleEscape() [256]byte {
	var t [256]byte
	t['"'] = '"'
	t['\\'] = '\\'
	t['/'] = '/'
	t['\''] = '\''
	t['b'] = '\b'
	t['f'] = '\f'
	t['n'] = '\n'
	t['r'] = '\r'
	t['t'] = '\t'
	return t
}

func unsafeString(b []byte) string {
	return unsafe.String(unsafe.SliceData(b), len(b))
}

func isSurrogate(r rune) bool {
	return 0xd800 <= r && r < 0xe000
}

func decodeSurrogates(r1, r2 rune) rune {
	if 0xd800 <= r1 && r1 < 0xdc00 && 0xdc00 <= r2 && r2 < 0xe000 {
		return (r1-0xd800)<<10 | (r2 - 0xdc00) + 0x10000
	}
	return unicode.ReplacementChar
}

func appendUnicodeEscape(dst, body []byte, i int) ([]byte, int, bool) {
	r := getu4(body[i:])
	if r < 0 {
		return dst, i, false
	}
	i += 6
	if isSurrogate(r) {
		if dec := decodeSurrogates(r, getu4(body[i:])); dec != unicode.ReplacementChar {
			return utf8.AppendRune(dst, dec), i + 6, true
		}
		r = unicode.ReplacementChar
	}
	return utf8.AppendRune(dst, r), i, true
}

func appendEscape(dst, body []byte, i int) ([]byte, int, bool) {
	if i+1 >= len(body) {
		return dst, i, false
	}
	c := body[i+1]
	if r := simpleEscape[c]; r != 0 {
		return append(dst, r), i + 2, true
	}
	if c != 'u' {
		return dst, i, false
	}
	return appendUnicodeEscape(dst, body, i)
}

func validHighRuneLen(b []byte) int {
	c := b[0]
	if c >= 0xC2 && c <= 0xDF && len(b) >= 2 && b[1]^0x80 < 0x40 {
		return 2
	}
	if ((c >= 0xE1 && c <= 0xEC) || c >= 0xEE) && c <= 0xEF && len(b) >= 3 && ((b[1]^0x80)|(b[2]^0x80)) < 0x40 {
		return 3
	}
	return validHighRuneLenRare(b, c)
}

func validHighRuneLenRare(b []byte, c byte) int {
	switch {
	case c == 0xE0:
		if len(b) >= 3 && b[1] >= 0xA0 && b[1] <= 0xBF && b[2]^0x80 < 0x40 {
			return 3
		}
	case c == 0xED:
		if len(b) >= 3 && b[1] >= 0x80 && b[1] <= 0x9F && b[2]^0x80 < 0x40 {
			return 3
		}
	case c == 0xF0:
		if len(b) >= 4 && b[1] >= 0x90 && b[1] <= 0xBF && ((b[2]^0x80)|(b[3]^0x80)) < 0x40 {
			return 4
		}
	case c >= 0xF1 && c <= 0xF3:
		if len(b) >= 4 && ((b[1]^0x80)|(b[2]^0x80)|(b[3]^0x80)) < 0x40 {
			return 4
		}
	case c == 0xF4:
		if len(b) >= 4 && b[1] >= 0x80 && b[1] <= 0x8F && ((b[2]^0x80)|(b[3]^0x80)) < 0x40 {
			return 4
		}
	}
	return 0
}

func appendUnquoted(dst, body []byte) ([]byte, bool) {
	start := 0
	for i := 0; i < len(body); {
		i += indexStringSpecialBytes(body[i:])
		if i >= len(body) {
			break
		}
		c := body[i]
		switch {
		case c == '\\':
			if i > start {
				dst = append(dst, body[start:i]...)
			}
			var ok bool
			if dst, i, ok = appendEscape(dst, body, i); !ok {
				return dst, false
			}
			start = i
			for len(body)-i >= swarWordLen {
				m := swarStringSpecialMask(leUint64Bytes(body[i:]))
				if m == 0 {
					i += swarWordLen
					break
				}
				cand := i + swarFirstByte(m)
				if body[cand] != '\\' {
					i = cand
					break
				}
				if cand > start {
					dst = append(dst, body[start:cand]...)
				}
				if dst, i, ok = appendEscape(dst, body, cand); !ok {
					return dst, false
				}
				start = i
			}
		case c == '"' || c < ' ':
			if i > start {
				dst = append(dst, body[start:i]...)
			}
			return dst, false
		default:
			for i < len(body) && body[i] >= utf8.RuneSelf {
				size := validHighRuneLen(body[i:])
				if size == 0 {
					if i > start {
						dst = append(dst, body[start:i]...)
					}
					dst = append(dst, "\ufffd"...)
					i++
					start = i
					continue
				}
				i += size
			}
		}
	}
	if start < len(body) {
		dst = append(dst, body[start:]...)
	}
	return dst, true
}

func unquoteLiteralBytes(item string) ([]byte, bool) {
	if len(item) < 2 || item[0] != '"' || item[len(item)-1] != '"' {
		return nil, false
	}
	body := []byte(item[1 : len(item)-1])
	return appendUnquoted(make([]byte, 0, len(body)), body)
}

func unquoteLiteral(item string) (string, bool) {
	out, ok := unquoteLiteralBytes(item)
	if !ok {
		return "", false
	}
	return unsafeString(out), true
}
