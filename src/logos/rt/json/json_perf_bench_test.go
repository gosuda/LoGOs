// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package json

import (
	"strings"
	"testing"
)

func BenchmarkJSONIntQEightFields(b *testing.B) {
	data := []byte(`{"a":"12345","b":"-123456","c":"7890","d":"42","e":"1001","f":"-600","g":"123456789","h":"92"}`)
	var got [8]int
	b.ReportAllocs()
	for b.Loop() {
		s := NewScanner(data, nil)
		if !s.Object() {
			b.Fatal(s.End())
		}
		n := 0
		for s.Next() {
			IntQ(&s, &got[n])
			n++
		}
		if err := s.End(); err != nil || n != len(got) {
			b.Fatalf("decoded %d fields: %v", n, err)
		}
	}
	if got != [8]int{12345, -123456, 7890, 42, 1001, -600, 123456789, 92} {
		b.Fatalf("decoded %v", got)
	}
}

func BenchmarkJSONWalkEightFields(b *testing.B) {
	value := any(struct {
		ID     int    `json:"id,string"`
		Name   string `json:"name"`
		Age    int    `json:"age,omitempty"`
		City   string `json:"city,omitempty"`
		Active bool   `json:"active"`
		Count  uint   `json:"count,omitzero"`
		Rank   int    `json:"rank,string,omitempty"`
		Bio    string
	}{ID: 42, Name: "Ann", City: "Lima", Active: true, Rank: 3, Bio: "Writer"})
	buf := make([]byte, 0, 128)
	b.ReportAllocs()
	for b.Loop() {
		var walk Walk
		var err error
		buf, err = walk.AppendAny(buf[:0], value)
		if err != nil {
			b.Fatal(err)
		}
	}
	if string(buf) != `{"id":"42","name":"Ann","city":"Lima","active":true,"rank":"3","Bio":"Writer"}` {
		b.Fatalf("encoded %s", buf)
	}
}

func BenchmarkJSONParseMagnitude(b *testing.B) {
	for _, tc := range []struct {
		digits string
		want   uint64
	}{
		{"12345", 12345},
		{"9999999999999999999", 9999999999999999999},
		{"18446744073709551615", 18446744073709551615},
	} {
		b.Run(tc.digits, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if got, ok := parseMagnitude(tc.digits); !ok || got != tc.want {
					b.Fatalf("parsed %s as %d, ok=%t", tc.digits, got, ok)
				}
			}
		})
	}
}

func BenchmarkJSONDecodeEscapes4096(b *testing.B) {
	for _, tc := range []struct {
		name   string
		period int
	}{
		{"Escapes", 64},
		{"EscapeEvery8", 8},
	} {
		b.Run(tc.name, func(b *testing.B) {
			text := benchEscapedASCII(4096, tc.period)
			data := AppendEscaped([]byte(`{"A":"`), text)
			data = append(data, '"', '}')
			var got string
			b.SetBytes(int64(len(data)))
			b.ReportAllocs()
			for b.Loop() {
				value, err := decodeSingleBytes(data, String[string])
				if err != nil {
					b.Fatal(err)
				}
				got = value.A
			}
			if got != text {
				b.Fatal("decoded string differs from input")
			}
		})
	}
}

func BenchmarkJSONFeedString4096(b *testing.B) {
	cases := []struct {
		name string
		raw  []byte
	}{
		{"ASCII", []byte(`"` + strings.Repeat("abcdefghijklmnopqrstuvwxyz012345", 128) + `"`)},
		{"UTF8", []byte(`"` + strings.Repeat("한글데이터처리🚀café ", 186) + `"`)},
		{"Escapes", []byte(`"` + strings.Repeat(`abcdefghijklmnopqrstuvwxyz0123456789abcdefghijklmnopqrstuvwxyz\n`, 64) + `"`)},
		{"EscapeEvery8", []byte(`"` + strings.Repeat(`abcdefg\n`, 512) + `"`)},
	}
	for _, tc := range cases {
		b.Run(tc.name+"/Full", func(b *testing.B) {
			b.SetBytes(int64(len(tc.raw)))
			b.ReportAllocs()
			var fs FeedScanner
			for b.Loop() {
				fs.Reset()
				fs.Feed(tc.raw)
				fs.End()
				for {
					if tok, ok := fs.Next(); !ok || tok.Kind == TokenEndOfDocument {
						break
					}
				}
				if err := fs.Err(); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run(tc.name+"/Chunk64", func(b *testing.B) {
			b.SetBytes(int64(len(tc.raw)))
			b.ReportAllocs()
			var fs FeedScanner
			for b.Loop() {
				fs.Reset()
				for off := 0; off < len(tc.raw); off += 64 {
					end := min(len(tc.raw), off+64)
					fs.Feed(tc.raw[off:end])
					if end == len(tc.raw) {
						fs.End()
					}
					for {
						if tok, ok := fs.Next(); !ok || tok.Kind == TokenEndOfDocument {
							break
						}
					}
				}
				if err := fs.Err(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
