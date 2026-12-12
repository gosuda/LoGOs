// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

/*
The MIT License (Expat)

Copyright (c) Zig contributors

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in
all copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN
THE SOFTWARE.
*/

// Package phc parses and formats PHC password-hashing strings:
//
//	$id[$v=version][$name=value,...][$salt[$hash]]
//
// The salt and hash sections hold unpadded standard base64. Names use
// the PHC identifier set [a-z0-9-], at most 32 characters; values use
// [A-Za-z0-9/+.-] and may be empty. Naming a parameter "v" or repeating
// a name is an error. Version and Uint values use canonical decimal
// with no leading zeros. Inputs longer than MaxLen are rejected.
//
// The grammar follows the PHC string format specification published at
// c2sp.org/phc-strings, and the structure follows the deserialize and
// serialize routines of Zig lib/std/crypto/phc_encoding.zig at revision
// 58e50735afef01380e7887c10d0ed4c0b95afbf1 under MIT. This package is
// stricter than the Zig routines: it validates the identifier, rejects
// empty salt and hash sections, rejects non-canonical base64 trailing
// bits, and rejects non-canonical decimals.
package phc

import (
	"encoding/base64"
	"strconv"
	"strings"
)

// MaxLen bounds accepted input length so untrusted strings cannot force
// unbounded allocation while decoding.
const MaxLen = 4096

// Param is one name=value entry of the parameter section, in input order.
type Param struct {
	Key   string
	Value string
}

// Hash is a parsed PHC string. Salt and Hash are nil when their sections
// are absent. A Hash with Hash set but Salt nil never parses back; Parse
// never produces one.
type Hash struct {
	ID         string
	Version    uint64
	HasVersion bool
	Params     []Param
	Salt       []byte
	Hash       []byte
}

// Error reports why a PHC string was rejected. Field names the offending
// section, or a parameter name for Uint failures. Offset is the byte
// offset of that section, or -1 when the failure has no position.
type Error struct {
	Field  string
	Offset int
	Reason string
}

// Error renders the failure with its section and byte offset.
func (e *Error) Error() string {
	s := "phc: invalid " + e.Field
	if e.Offset >= 0 {
		s += " at byte " + strconv.Itoa(e.Offset)
	}
	return s + ": " + e.Reason
}

// Parse decodes a PHC string into a Hash, rejecting any input outside
// the strict grammar.
func Parse(s string) (Hash, error) {
	var h Hash
	if len(s) > MaxLen {
		return h, &Error{Field: "input", Offset: -1, Reason: "longer than MaxLen"}
	}
	if len(s) == 0 || s[0] != '$' {
		return h, &Error{Field: "input", Offset: 0, Reason: "must start with '$'"}
	}
	c := cursor{rest: s[1:], off: 1}
	id, _, more := c.next()
	if !validName(id) {
		return h, &Error{Field: "id", Offset: 1, Reason: "bad identifier"}
	}
	h.ID = id
	if !more {
		return h, nil
	}
	if done, err := parseVersion(&h, &c); err != nil || done {
		return h, err
	}
	if done, err := parseParamsSection(&h, &c); err != nil || done {
		return h, err
	}
	return parseSaltHash(&h, &c)
}

// Uint returns the named parameter as a canonical decimal uint64.
func (h Hash) Uint(name string) (uint64, error) {
	for _, p := range h.Params {
		if p.Key != name {
			continue
		}
		v, good := parseDecimal(p.Value)
		if !good {
			return 0, &Error{Field: name, Offset: -1, Reason: "not a decimal uint"}
		}
		return v, nil
	}
	return 0, &Error{Field: name, Offset: -1, Reason: "unknown parameter"}
}

// String formats the canonical PHC string for the Hash: Parse(String(h))
// equals h for every Hash that Parse produced.
func (h Hash) String() string {
	n := 1 + len(h.ID)
	if h.HasVersion {
		n += 3 + decimalLen(h.Version)
	}
	for _, p := range h.Params {
		n += 2 + len(p.Key) + len(p.Value)
	}
	if h.Salt != nil {
		n += 1 + base64.RawStdEncoding.EncodedLen(len(h.Salt))
		if h.Hash != nil {
			n += 1 + base64.RawStdEncoding.EncodedLen(len(h.Hash))
		}
	}
	out := make([]byte, 0, n)
	out = append(out, '$')
	out = append(out, h.ID...)
	if h.HasVersion {
		out = append(out, "$v="...)
		out = strconv.AppendUint(out, h.Version, 10)
	}
	if len(h.Params) > 0 {
		out = append(out, '$')
		for i, p := range h.Params {
			if i > 0 {
				out = append(out, ',')
			}
			out = append(out, p.Key...)
			out = append(out, '=')
			out = append(out, p.Value...)
		}
	}
	if h.Salt != nil {
		out = append(out, '$')
		out = base64.RawStdEncoding.AppendEncode(out, h.Salt)
		if h.Hash != nil {
			out = append(out, '$')
			out = base64.RawStdEncoding.AppendEncode(out, h.Hash)
		}
	}
	return string(out)
}

// cursor walks $-separated fields while tracking byte offsets.
type cursor struct {
	rest string
	off  int
}

// next cuts the next field and advances past its separator.
func (c *cursor) next() (field string, foff int, more bool) {
	field, c.rest, more = strings.Cut(c.rest, "$")
	foff = c.off
	c.off += 1 + len(field)
	return field, foff, more
}

// peek reads the next field without consuming it.
func (c *cursor) peek() (field string, foff int, more bool) {
	field, _, more = strings.Cut(c.rest, "$")
	return field, c.off, more
}

// parseVersion consumes a $v=decimal field when present. It reports done
// when the version field was also the last field.
func parseVersion(h *Hash, c *cursor) (bool, error) {
	field, foff, more := c.peek()
	v, ok := cutVersion(field)
	if !ok {
		return false, nil
	}
	c.next()
	ver, good := parseDecimal(v)
	if !good {
		return true, &Error{Field: "version", Offset: foff, Reason: "bad decimal version"}
	}
	h.Version, h.HasVersion = ver, true
	return !more, nil
}

// parseParamsSection consumes a $name=value,... field when present. It
// reports done when the parameter field was also the last field.
func parseParamsSection(h *Hash, c *cursor) (bool, error) {
	field, foff, more := c.peek()
	if !strings.Contains(field, "=") {
		return false, nil
	}
	c.next()
	params, perr := parseParams(field, foff)
	if perr != nil {
		return true, perr
	}
	h.Params = params
	return !more, nil
}

// parseSaltHash consumes the trailing salt and optional hash sections.
func parseSaltHash(h *Hash, c *cursor) (Hash, error) {
	field, foff, more := c.next()
	salt, serr := parseBinary(field, "salt", foff)
	if serr != nil {
		return *h, serr
	}
	h.Salt = salt
	if !more {
		return *h, nil
	}
	field, foff, more = c.next()
	hash, herr := parseBinary(field, "hash", foff)
	if herr != nil {
		return *h, herr
	}
	h.Hash = hash
	if more {
		return *h, &Error{Field: "input", Offset: foff + 1 + len(field), Reason: "too many sections"}
	}
	return *h, nil
}

// paramSetThreshold is the number of parameters at which duplicate
// detection switches from scanning the output slice to a name set:
// below this many parameters it scans the output slice (allocation-light
// for small inputs), and at and above it uses a set of seen names.
const paramSetThreshold = 8

// parseParams splits a parameter section into its entries and rejects an
// empty entry, a malformed entry, and a repeated name.
func parseParams(field string, off int) ([]Param, *Error) {
	if len(field) > 0 && field[len(field)-1] == ',' {
		return nil, &Error{Field: "params", Offset: off, Reason: "empty entry"}
	}
	var out []Param
	var seen map[string]struct{}
	for len(field) > 0 {
		var entry string
		entry, field, _ = strings.Cut(field, ",")
		p, reason := parseParam(entry)
		if reason == "" {
			if seen == nil && len(out)+1 >= paramSetThreshold {
				seen = make(map[string]struct{}, len(out)+1)
				for _, prev := range out {
					seen[prev.Key] = struct{}{}
				}
			}
			if seen != nil {
				if _, dup := seen[p.Key]; dup {
					reason = "duplicate parameter name"
				} else {
					seen[p.Key] = struct{}{}
				}
			} else if hasKey(out, p.Key) {
				reason = "duplicate parameter name"
			}
		}
		if reason != "" {
			return nil, &Error{Field: "params", Offset: off, Reason: reason}
		}
		out = append(out, p)
	}
	return out, nil
}

// parseParam splits one name=value entry. It returns the reason the entry
// is invalid, or "" for a valid entry: the name uses the identifier set,
// is not the reserved "v", and the value uses the value set.
func parseParam(entry string) (Param, string) {
	key, value, found := strings.Cut(entry, "=")
	if !found {
		return Param{}, "entry without '='"
	}
	if !validName(key) {
		return Param{}, "bad parameter name"
	}
	if key == "v" {
		return Param{}, "reserved parameter name"
	}
	for i := range len(value) {
		if !isValueByte(value[i]) {
			return Param{}, "bad parameter value"
		}
	}
	return Param{Key: key, Value: value}, ""
}

// hasKey reports whether params holds an entry named key.
func hasKey(params []Param, key string) bool {
	for _, p := range params {
		if p.Key == key {
			return true
		}
	}
	return false
}

// parseBinary decodes an unpadded standard base64 section, rejecting
// empty input and non-canonical trailing bits.
func parseBinary(field, name string, off int) ([]byte, *Error) {
	if len(field) == 0 {
		return nil, &Error{Field: name, Offset: off, Reason: "must not be empty"}
	}
	raw, err := base64.RawStdEncoding.DecodeString(field)
	if err != nil {
		return nil, &Error{Field: name, Offset: off, Reason: "bad base64"}
	}
	if base64.RawStdEncoding.EncodeToString(raw) != field {
		return nil, &Error{Field: name, Offset: off, Reason: "non-canonical base64"}
	}
	return raw, nil
}

// cutVersion strips the v= prefix that marks a version field.
func cutVersion(field string) (string, bool) {
	if len(field) > 2 && field[0] == 'v' && field[1] == '=' {
		return field[2:], true
	}
	return "", false
}

// parseDecimal reads canonical PHC decimal: digits only, no leading
// zeros, fitting in a uint64.
func parseDecimal(s string) (uint64, bool) {
	if len(s) == 0 || len(s) > 1 && s[0] == '0' {
		return 0, false
	}
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
	}
	v, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

// decimalLen counts the digits of the canonical decimal form of v.
func decimalLen(v uint64) int {
	n := 1
	for v >= 10 {
		v /= 10
		n++
	}
	return n
}

// validName checks the PHC identifier set [a-z0-9-] within 32 characters.
func validName(s string) bool {
	if len(s) == 0 || len(s) > 32 {
		return false
	}
	for i := range len(s) {
		if !isNameByte(s[i]) {
			return false
		}
	}
	return true
}

// isNameByte reports PHC identifier bytes: lowercase, digits, minus.
func isNameByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-'
}

// isValueByte reports PHC parameter value bytes.
func isValueByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
		c == '/' || c == '+' || c == '.' || c == '-'
}
