// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// The Zig test vectors are copyright (c) Zig contributors. See phc.go for the MIT license.

package phc_test

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"logos/crypto/phc"
)

// zigVectors are the round-trip inputs of the "phc format -
// encoding/decoding" test in Zig lib/std/crypto/phc_encoding.zig at
// revision 9e80795623aa826ec03d014ccf767ea30156d699 (lines 277-386),
// plus the Argon2 reference string from the PHC string format
// specification (c2sp.org/phc-strings, section Example). Each must parse
// and re-format to the identical string.
var zigVectors = []string{
	"$argon2id$v=19$key=a2V5,m=4096,t=0,p=1$X1NhbHQAAAAAAAAAAAAAAA$bWh++MKN1OiFHKgIWTLvIi1iHicmHH7+Fv3K88ifFfI",
	"$scrypt$v=1$ln=15,r=8,p=1$c2FsdHNhbHQ$dGVzdHBhc3M",
	"$scrypt",
	"$scrypt$v=1",
	"$scrypt$ln=15,r=8,p=1",
	"$scrypt$c2FsdHNhbHQ",
	"$scrypt$v=1$ln=15,r=8,p=1$c2FsdHNhbHQ",
	"$scrypt$v=1$ln=15,r=8,p=1",
	"$scrypt$v=1$c2FsdHNhbHQ$dGVzdHBhc3M",
	"$scrypt$v=1$c2FsdHNhbHQ",
	"$scrypt$c2FsdHNhbHQ$dGVzdHBhc3M",
	"$argon2id$v=19$m=65536,t=2,p=1$gZiV/M1gPc22ElAH/Jh1Hw$CWOrkoo7oJBQ/iyh7uJ0LO2aLEfrHwTWllSAxT0zRno",
}

func TestParseZigVectorsRoundTrip(t *testing.T) {
	for _, s := range zigVectors {
		h, err := phc.Parse(s)
		if err != nil {
			t.Fatalf("Parse(%q) = %v", s, err)
		}
		if got := h.String(); got != s {
			t.Fatalf("String(Parse(%q)) = %q", s, got)
		}
	}
}

func TestParseZigArgon2idFields(t *testing.T) {
	h, err := phc.Parse(zigVectors[0])
	if err != nil {
		t.Fatal(err)
	}
	if h.ID != "argon2id" {
		t.Fatalf("ID = %q, want argon2id", h.ID)
	}
	if !h.HasVersion || h.Version != 19 {
		t.Fatalf("version = %d has %v, want 19 true", h.Version, h.HasVersion)
	}
	want := []phc.Param{
		{Key: "key", Value: "a2V5"},
		{Key: "m", Value: "4096"},
		{Key: "t", Value: "0"},
		{Key: "p", Value: "1"},
	}
	if len(h.Params) != len(want) {
		t.Fatalf("Params = %v, want %v", h.Params, want)
	}
	for i, p := range want {
		if h.Params[i] != p {
			t.Fatalf("Params[%d] = %v, want %v", i, h.Params[i], p)
		}
	}
	if got := string(h.Salt[:5]); got != "_Salt" {
		t.Fatalf("Salt prefix = %q, want _Salt", got)
	}
	if len(h.Salt) != 16 || len(h.Hash) != 32 {
		t.Fatalf("Salt/Hash lengths = %d/%d, want 16/32", len(h.Salt), len(h.Hash))
	}
}

func TestParseZigScryptSaltHashBytes(t *testing.T) {
	h, err := phc.Parse(zigVectors[1])
	if err != nil {
		t.Fatal(err)
	}
	if string(h.Salt) != "saltsalt" {
		t.Fatalf("Salt = %q, want saltsalt", h.Salt)
	}
	if string(h.Hash) != "testpass" {
		t.Fatalf("Hash = %q, want testpass", h.Hash)
	}
	for _, tc := range []struct {
		name string
		want uint64
	}{
		{"ln", 15},
		{"r", 8},
		{"p", 1},
	} {
		if got, err := h.Uint(tc.name); err != nil || got != tc.want {
			t.Fatalf("Uint(%q) = %d, %v; want %d, nil", tc.name, got, err, tc.want)
		}
	}
}

func TestParseSpecArgon2Reference(t *testing.T) {
	h, err := phc.Parse(zigVectors[len(zigVectors)-1])
	if err != nil {
		t.Fatal(err)
	}
	if h.ID != "argon2id" || !h.HasVersion || h.Version != 19 {
		t.Fatalf("id/version = %q/%d, want argon2id/19", h.ID, h.Version)
	}
	for _, tc := range []struct {
		name string
		want uint64
	}{
		{"m", 65536},
		{"t", 2},
		{"p", 1},
	} {
		if got, err := h.Uint(tc.name); err != nil || got != tc.want {
			t.Fatalf("Uint(%q) = %d, %v; want %d, nil", tc.name, got, err, tc.want)
		}
	}
	if len(h.Salt) != 16 || len(h.Hash) != 32 {
		t.Fatalf("Salt/Hash lengths = %d/%d, want 16/32", len(h.Salt), len(h.Hash))
	}
}

func TestParseBareID(t *testing.T) {
	h, err := phc.Parse("$scrypt")
	if err != nil {
		t.Fatal(err)
	}
	if h.ID != "scrypt" || h.HasVersion || h.Params != nil || h.Salt != nil || h.Hash != nil {
		t.Fatalf("bare id parsed as %+v", h)
	}
}

func TestParseEmptyParamValueAllowed(t *testing.T) {
	h, err := phc.Parse("$argon2id$k=$c2FsdA")
	if err != nil {
		t.Fatal(err)
	}
	if len(h.Params) != 1 || h.Params[0].Key != "k" || h.Params[0].Value != "" {
		t.Fatalf("Params = %v", h.Params)
	}
	if string(h.Salt) != "salt" {
		t.Fatalf("Salt = %q, want salt", h.Salt)
	}
}

// rejectTable holds inputs that strict PHC grammar must refuse, with the
// section each one violates.
var rejectTable = []string{
	"",
	"argon2id$v=19$m=1",
	"$",
	"$argon2id$",
	"$argon2id$$c2FsdA",
	"$Argon2id$v=19",
	"$argon2_id$v=1",
	"$argon2id $v=1",
	"$" + strings.Repeat("a", 33),
	"$argon2id$v=",
	"$argon2id$v=1a",
	"$argon2id$v=01",
	"$argon2id$v=-1",
	"$argon2id$v=18446744073709551616",
	"$argon2id$v=1,2",
	"$argon2id$v=1$v=2",
	"$argon2id$m",
	"$argon2id$m=1,n",
	"$argon2id$M=1",
	"$argon2id$m=1,m=2",
	"$argon2id$m=1,v=2",
	"$argon2id$" + strings.Repeat("k", 33) + "=1",
	"$argon2id$m=1 2",
	"$argon2id$m=a=b",
	"$argon2id$=1",
	"$argon2id$m=1$",
	"$scrypt$c2FsdA$dGVzdA$extra",
	"$scrypt$c2Fs!A",
	"$scrypt$c2Fs-A",
	"$scrypt$abcde$dGVzdA",
	"$scrypt$AC$dGVzdA",
	"$scrypt$c2FsdA$ABC",
	"$scrypt$c2FsdHNhbHQ$",
	"$scrypt$v=1$$dGVzdA",
	"$argon2id$" + strings.Repeat("m=9,", 1100),
	"$argon2id$m=1,$c2FsdA",
}

func TestParseRejectsMalformed(t *testing.T) {
	for _, s := range rejectTable {
		h, err := phc.Parse(s)
		if err == nil {
			t.Fatalf("Parse(%q) = %+v, want error", s, h)
		}
		if _, ok := errors.AsType[*phc.Error](err); !ok {
			t.Fatalf("Parse(%q) error %T (%v) is not *phc.Error", s, err, err)
		}
	}
}

func TestParseNameLength(t *testing.T) {
	for _, n := range []int{31, 32, 33} {
		name := strings.Repeat("a", n)
		for _, s := range []string{"$" + name, "$id$" + name + "=1"} {
			_, err := phc.Parse(s)
			if (err == nil) != (n <= 32) {
				t.Fatalf("Parse(%q) error = %v, want success only up to 32 bytes", s, err)
			}
		}
	}
}

func TestParseLengthLimit(t *testing.T) {
	const prefix = "$id$key="
	for _, n := range []int{phc.MaxLen - 1, phc.MaxLen, phc.MaxLen + 1} {
		s := prefix + strings.Repeat("a", n-len(prefix))
		h, err := phc.Parse(s)
		if n > phc.MaxLen {
			if perr, ok := errors.AsType[*phc.Error](err); !ok || perr.Field != "input" {
				t.Fatalf("Parse(%d bytes) error = %v, want input error", n, err)
			}
			continue
		}
		if err != nil || h.String() != s {
			t.Fatalf("Parse(%d bytes) did not round trip: %v", n, err)
		}
	}
}

func TestParseRejectsOverlongByLength(t *testing.T) {
	s := "$argon2id$" + strings.Repeat("m=9,", 1100)
	if len(s) <= phc.MaxLen {
		t.Fatalf("len(s) = %d, want > MaxLen (%d)", len(s), phc.MaxLen)
	}
	h, err := phc.Parse(s)
	if err == nil {
		t.Fatalf("Parse(%q) = %+v, want error", s, h)
	}
	perr, ok := errors.AsType[*phc.Error](err)
	if !ok {
		t.Fatalf("Parse(%q) error %T (%v) is not *phc.Error", s, err, err)
	}
	if perr.Field != "input" || !strings.Contains(perr.Reason, "MaxLen") {
		t.Fatalf("Parse(%q) error = %+v, want Field=input and Reason containing MaxLen", s, perr)
	}
}

func TestParseManyParamsOrderAndDuplicate(t *testing.T) {
	const n = 300
	names := make([]string, 0, n)
	var b strings.Builder
	b.WriteString("$argon2id$")
	for i := range n {
		if i > 0 {
			b.WriteByte(',')
		}
		name := "p" + strconv.Itoa(i)
		names = append(names, name)
		b.WriteString(name)
		b.WriteByte('=')
	}
	s := b.String()
	if len(s) > phc.MaxLen {
		t.Fatalf("len(s) = %d, want <= MaxLen (%d)", len(s), phc.MaxLen)
	}
	h, err := phc.Parse(s)
	if err != nil {
		t.Fatalf("Parse(many params) = %v", err)
	}
	if len(h.Params) != n {
		t.Fatalf("len(Params) = %d, want %d", len(h.Params), n)
	}
	for i, name := range names {
		if h.Params[i].Key != name || h.Params[i].Value != "" {
			t.Fatalf("Params[%d] = %+v, want %+v", i, h.Params[i], phc.Param{Key: name})
		}
	}

	dup := s + "," + names[0] + "="
	_, err = phc.Parse(dup)
	if err == nil {
		t.Fatalf("Parse(duplicate %q) = nil error, want duplicate error", names[0])
	}
	perr, ok := errors.AsType[*phc.Error](err)
	if !ok {
		t.Fatalf("Parse(duplicate) error %T (%v) is not *phc.Error", err, err)
	}
	if perr.Reason != "duplicate parameter name" {
		t.Fatalf("Parse(duplicate %q) error = %+v, want Reason %q", names[0], perr, "duplicate parameter name")
	}

	small := "$argon2id$m=4096,t=2,p=1"
	if _, err := phc.Parse(small); err != nil {
		t.Fatalf("Parse(%q) = %v", small, err)
	}
	// Inputs below the set threshold never build the name set, which
	// the threshold branch in parseParams shows structurally.
}

func TestUintMissingAndMalformed(t *testing.T) {
	h, err := phc.Parse("$argon2id$v=19$key=a2V5,m=4096$c2FsdA")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Uint("t"); err == nil {
		t.Fatal("Uint(missing) = nil error")
	} else {
		if _, ok := errors.AsType[*phc.Error](err); !ok {
			t.Fatalf("Uint error %T is not *phc.Error", err)
		}
	}
	if _, err := h.Uint("key"); err == nil {
		t.Fatal("Uint(non-decimal) = nil error")
	}
	bad, err := phc.Parse("$argon2id$big=9999999999999999999999$c2FsdA")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bad.Uint("big"); err == nil {
		t.Fatal("Uint(overflow) = nil error")
	}
	padded, err := phc.Parse("$argon2id$z=007$c2FsdA")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := padded.Uint("z"); err == nil {
		t.Fatal("Uint(leading-zero) = nil error")
	}
}
