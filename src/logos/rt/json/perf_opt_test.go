// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package json

import (
	"bytes"
	stdjson "encoding/json"
	"reflect"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"
)

type walkAnonInner struct {
	Inner walkAnonCycle `json:"inner"`
	Leaf  string        `json:"leaf,omitempty"`
}

type walkAnonCycle struct {
	N int `json:"n"`
	*walkAnonInner
}

func TestWalkRecursiveEmbeddedPointerStruct(t *testing.T) {
	vNil := walkAnonCycle{N: 1}
	checkAnyParity(t, "nil embedded ptr cycle", vNil)

	vNonNil := walkAnonCycle{
		N: 1,
		walkAnonInner: &walkAnonInner{
			Inner: walkAnonCycle{N: 2},
			Leaf:  "ok",
		},
	}
	checkAnyParity(t, "non-nil embedded ptr cycle", vNonNil)

	unnamedInner := reflect.StructOf([]reflect.StructField{
		{Name: "Cycle", Type: reflect.TypeFor[walkAnonCycle](), Tag: `json:"cycle"`},
	})
	outer := reflect.StructOf([]reflect.StructField{
		{Name: "AnonPtr", Type: reflect.PointerTo(unnamedInner), Anonymous: true},
	})
	rv := reflect.New(outer).Elem()
	checkAnyParity(t, "nil unnamed embedded ptr", rv.Interface())

	inVal := reflect.New(unnamedInner)
	inVal.Elem().Field(0).Set(reflect.ValueOf(walkAnonCycle{N: 7}))
	rv.Field(0).Set(inVal)
	checkAnyParity(t, "non-nil unnamed embedded ptr", rv.Interface())
}

func TestWalkConcurrentTypeCache(t *testing.T) {
	type concurrentItem struct {
		ID     int       `json:"id,string"`
		Name   string    `json:"name"`
		Tags   []string  `json:"tags,omitempty"`
		Raw    []byte    `json:"raw"`
		Scores []int     `json:"scores"`
		Text   walkBothT `json:"text"`
	}
	val := concurrentItem{
		ID:     99,
		Name:   "Ada <Lovelace>",
		Raw:    []byte("hello"),
		Scores: []int{1, 2, 3},
		Text:   walkBothT{V: 7},
	}
	want, err := stdjson.Marshal(val)
	if err != nil {
		t.Fatal(err)
	}
	ptrWant, err := stdjson.Marshal(&val)
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	for g := range 16 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := range 50 {
				var w Walk
				if (id+i)%2 == 0 {
					got, err := w.AppendAny(nil, val)
					if err != nil || !bytes.Equal(got, want) {
						t.Errorf("value encode mismatch: got %s (%v), want %s", got, err, want)
						return
					}
				} else {
					got, err := w.AppendAny(nil, &val)
					if err != nil || !bytes.Equal(got, ptrWant) {
						t.Errorf("ptr encode mismatch: got %s (%v), want %s", got, err, ptrWant)
						return
					}
				}
			}
		}(g)
	}
	wg.Wait()
}

func TestSWARProbeHandoffBoundaries(t *testing.T) {
	lengths := []int{0, 1, 7, 8, 9, 15, 16, 31, 32, 33, 63, 64, 65, 127, 128, 129, 159, 160, 161, 255, 256, 257, 300}
	specials := []string{`"`, `\`, "\n", "\x00", "\x1f", "<", ">", "&", "\x7f", "é", "日", "\u2028", "\xff", "😀"}
	for _, n := range lengths {
		base := []byte(strings.Repeat("a", n))
		checkEscape(t, string(base))
		checkScanString(t, quotedInput(0, base, `"`), 0)
		checkAppendUnquoted(t, base, 0)

		positions := []int{0, 1, 7, 8, 31, 32, 120, 127, 128, 129, 159, 160, 255, 256, n - 1}
		for _, pos := range positions {
			if pos < 0 || pos >= n {
				continue
			}
			for _, sp := range specials {
				if pos+len(sp) > n {
					continue
				}
				buf := bytes.Clone(base)
				copy(buf[pos:], sp)
				checkEscape(t, string(buf))
				if sp != `"` && sp != `\` {
					checkScanString(t, quotedInput(0, buf, `"`), 0)
					checkAppendUnquoted(t, buf, 0)
				}
			}
		}
	}
}

func TestFusedIntegerBoundaryParity(t *testing.T) {
	boundaryNums := []string{
		"0", "-0", "1", "-1", "9", "-9",
		"10", "-10", "127", "128", "-128", "-129", "255", "256",
		"999999999999999999", "-999999999999999999",
		"9223372036854775807", "9223372036854775808",
		"-9223372036854775808", "-9223372036854775809",
		"9999999999999999999", "-9999999999999999999",
		"10000000000000000000", "18446744073709551615", "18446744073709551616",
		"99999999999999999999", "-99999999999999999999",
		"0.0", "-0.0", "12.34", "-12.34", "1e2", "0e0", "-0e0",
		"01", "-01", "1.", "1e", "1e+", "-",
	}
	checkSingle(t, boundaryNums, Int[int64])
	checkSingle(t, boundaryNums, Int[int8])
	checkSingle(t, boundaryNums, Uint[uint64])
	checkSingle(t, boundaryNums, Uint[uint8])
}

func TestExhaustiveInlineUTF8Parity(t *testing.T) {
	var buf [utf8.UTFMax]byte
	for r := rune(0x80); r <= utf8.MaxRune; r++ {
		if 0xD800 <= r && r <= 0xDFFF {
			continue
		}
		n := utf8.EncodeRune(buf[:], r)
		s := string(buf[:n])

		kind, gotR, size := classifyMulti(s, 0)
		if size != n {
			t.Fatalf("classifyMulti(U+%04X): size=%d, want %d", r, size, n)
		}
		if r == '\u2028' || r == '\u2029' {
			if kind != multiSeparator || gotR != r {
				t.Fatalf("classifyMulti(U+%04X): kind=%d r=U+%04X, want separator", r, kind, gotR)
			}
		} else if kind != multiClean {
			t.Fatalf("classifyMulti(U+%04X): kind=%d, want multiClean", r, kind)
		}

		if gotLen := validHighRuneLen(buf[:n]); gotLen != n {
			t.Fatalf("validHighRuneLen(U+%04X) = %d, want %d", r, gotLen, n)
		}
		if gotTrunc := validHighRuneLen(buf[:n-1]); gotTrunc != 0 {
			t.Fatalf("validHighRuneLen(truncated U+%04X) = %d, want 0", r, gotTrunc)
		}
	}

	badSeqs := [][]byte{
		{0x80},
		{0xBF},
		{0xC0, 0x80},
		{0xC1, 0xBF},
		{0xE0, 0x80, 0x80},
		{0xE0, 0x9F, 0xBF},
		{0xED, 0xA0, 0x80},
		{0xED, 0xBF, 0xBF},
		{0xF0, 0x80, 0x80, 0x80},
		{0xF0, 0x8F, 0xBF, 0xBF},
		{0xF4, 0x90, 0x80, 0x80},
		{0xF5, 0x80, 0x80, 0x80},
		{0xFF},
	}
	for _, seq := range badSeqs {
		if got := validHighRuneLen(seq); got != 0 {
			t.Fatalf("validHighRuneLen(%x) = %d, want 0", seq, got)
		}
		kind, _, size := classifyMulti(string(seq), 0)
		if kind != multiInvalid || size != 1 {
			t.Fatalf("classifyMulti(%x) = (%d, %d), want (multiInvalid, 1)", seq, kind, size)
		}
	}
}

func TestSinglePassScannerUTF8AndShortKeys(t *testing.T) {
	cases := []struct {
		name string
		raw  []byte
	}{
		{"short_ascii_keys", []byte(`{"id":"abc","x":"1","fifteen_ch_key!":"hello world"}`)},
		{"long_ascii_key", []byte(`{"sixteen_char_key":"val","twenty_character_key!":"val2"}`)},
		{"escaped_short_key", []byte(`{"a\nb":"line\nbreak","u\u003c":"<tag>&amp;"}`)},
		{"utf8_mixed_bridges", []byte(`{"한글":"서울 Namsa-eup 🚀 café \u2028 end","emoji":"😀🎉🔥 test 12345 🧪"}`)},
		{"invalid_utf8_in_key_and_val", append([]byte(`{"bad`), 0xff, 'k', '"', ':', '"', 'v', 0xfe, 'x', '"', '}')},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var want map[string]string
			if err := stdjson.Unmarshal(tc.raw, &want); err != nil {
				t.Fatalf("stdjson.Unmarshal: %v", err)
			}
			sc := NewScanner(tc.raw, (*struct{})(nil))
			if !sc.Object() {
				t.Fatalf("Object() = false, err=%v", sc.End())
			}
			got := map[string]string{}
			for sc.Next() {
				k := strings.Clone(sc.Key())
				var v string
				String(&sc, &v)
				got[k] = v
			}
			if err := sc.End(); err != nil {
				t.Fatalf("Scanner.End: %v", err)
			}
			if len(got) != len(want) {
				t.Fatalf("len(got)=%d, want %d", len(got), len(want))
			}
			for k, wv := range want {
				if gv, ok := got[k]; !ok || gv != wv {
					t.Fatalf("key %q: got %q (ok=%v), want %q", k, gv, ok, wv)
				}
			}
		})
	}
}

func TestFeedScannerUTF8ChunkBoundaries(t *testing.T) {
	payloadText := strings.Repeat("한글 ASCII bridge 🚀 café \n <tag> ", 24)
	encoded, err := stdjson.Marshal(payloadText)
	if err != nil {
		t.Fatal(err)
	}
	encoded = append([]byte(`"\uD83D\uDE80`), encoded[1:]...)
	wantText := "🚀" + payloadText

	for _, chunkSize := range []int{1, 2, 3, 4, 5, 7, 8, 13, 16, 31, 64, 128, len(encoded)} {
		var fs FeedScanner
		var assembled bytes.Buffer
		done := false
		for off := 0; off < len(encoded); off += chunkSize {
			end := min(len(encoded), off+chunkSize)
			fs.Feed(encoded[off:end])
			if end == len(encoded) {
				fs.End()
			}
			for {
				tok, ok := fs.Next()
				if !ok || tok.Kind == TokenEndOfDocument {
					break
				}
				switch tok.Kind {
				case TokenPartialString:
					assembled.Write(tok.Bytes)
				case TokenString:
					assembled.Write(tok.Bytes)
					done = true
				default:
					t.Fatalf("chunk=%d unexpected token kind %v", chunkSize, tok.Kind)
				}
			}
			if err := fs.Err(); err != nil {
				t.Fatalf("chunk=%d Err: %v", chunkSize, err)
			}
		}
		if !done || assembled.String() != wantText {
			t.Fatalf("chunk=%d assembled mismatch: done=%v len=%d want=%d", chunkSize, done, assembled.Len(), len(wantText))
		}
	}

	bad := []byte{'"', 'o', 'k', 0xED, 0xA0, 0x80, '"'}
	for _, split := range []int{1, 2, 3, 4, 5, len(bad)} {
		var fs FeedScanner
		fs.Feed(bad[:split])
		if split == len(bad) {
			fs.End()
		}
		for {
			if tok, ok := fs.Next(); !ok || tok.Kind == TokenEndOfDocument {
				break
			}
		}
		if split < len(bad) && fs.Err() == nil {
			fs.Feed(bad[split:])
			fs.End()
			for {
				if _, ok := fs.Next(); !ok {
					break
				}
			}
		}
		if fs.Err() == nil {
			t.Fatalf("split=%d expected syntax error on lone surrogate UTF-8 bytes", split)
		}
	}
}
