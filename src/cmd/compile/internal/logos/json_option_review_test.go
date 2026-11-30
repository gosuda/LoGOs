// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package logos

import (
	"strings"
	"testing"

	"cmd/compile/internal/syntax"
	"cmd/compile/internal/types2"
)

// ejectJSONReview lowers src (Logos syntax, no imports) and returns the
// ejected Go text, so the JSON review fixes can assert on the generated
// marshal and unmarshal code without running the built toolchain.
func ejectJSONReview(t *testing.T, name, src string) string {
	t.Helper()
	base := syntax.NewFileBase(name + ".lgo")
	file := ejectParse(t, base, []byte(src), syntax.LogosMode|syntax.CheckBranches)
	pkg, info := ejectCheck(t, file)
	edits := ejectLower(t, pkg, info, file, []byte(src))
	ejected, err := ApplyEdits([]byte(src), base, edits)
	if err != nil {
		t.Fatalf("ApplyEdits %s: %v", name, err)
	}
	return string(ejected)
}

// fakeJSONNumber builds an encoding/json.Number stand-in without importing
// encoding/json: the predicates under test key off the package path and
// the type name, not on export data.
func fakeJSONNumber() types2.Type {
	pkg := types2.NewPackage("encoding/json", "json")
	obj := types2.NewTypeName(syntax.Pos{}, pkg, "Number", nil)
	return types2.NewNamed(obj, types2.Typ[types2.String], nil)
}

// TestJSONOptionSliceCycleUsesSharedWalk pins T19: an optional slice that
// can reach back to its enclosing struct must encode its payload alone
// through the shared walk that tracks visits, so a self-referential value
// reports a cycle instead of recursing until the stack overflows. Before
// the fix the field went through MarshalField, which starts fresh cycle
// tracking; the nested envelope form must stay untouched.
func TestJSONOptionSliceCycleUsesSharedWalk(t *testing.T) {
	text := ejectJSONReview(t, "json_option_cycle", "package main\n\ntype Node struct {\nName string `json:\"name\"`\nKids []*Node? `json:\"kids,omitempty\"`\n}\n")
	if !strings.Contains(text, "EnterSlice") {
		t.Fatalf("optional slice payload does not use the shared walk:\n%s", text)
	}
	if !strings.Contains(text, "&(_logos_f1.Value)") {
		t.Fatalf("direct optional slice field does not encode its payload through the shared walk:\n%s", text)
	}
	if strings.Contains(text, "MarshalField(_logos_f1.Value)") {
		t.Fatalf("optional slice payload bypasses the walk through MarshalField:\n%s", text)
	}
	// The same payload-alone rule holds for an option field of any
	// walked struct, not just the root: Mid.Leaf must not take the
	// envelope reserved for options nested inside containers.
	nested := ejectJSONReview(t, "json_option_nested", "package main\n\ntype NLeaf struct {\nN int `json:\"n\"`\n}\n\ntype NMid struct {\nM int `json:\"m\"`\nLeaf NLeaf? `json:\"leaf\"`\n}\n\ntype NTop struct {\nT int `json:\"t\"`\nMid NMid? `json:\"mid\"`\n}\n")
	if !strings.Contains(nested, ".Leaf.Present") {
		t.Fatalf("nested struct option field does not check presence at the edge:\n%s", nested)
	}
	if strings.Contains(nested, "\"Value\"") {
		t.Fatalf("nested struct option field takes the container envelope:\n%s", nested)
	}
	// A struct skipped from static generation (embedded field here) has
	// no generated method, so encoding/json keeps the reflective
	// envelope for its option fields, and the walk must agree.
	embedded := ejectJSONReview(t, "json_option_embedded", "package main\n\ntype EPayload struct {\nN int `json:\"n\"`\n}\n\ntype ESkipped struct {\nEPayload\nBox EPayload? `json:\"box\"`\n}\n\ntype ERoot struct {\nItems []ESkipped `json:\"items\"`\n}\n")
	if !strings.Contains(embedded, "`\"Value\":`") {
		t.Fatalf("skipped struct option field does not keep the reflective envelope:\n%s", embedded)
	}
}

// TestJSONOptionNullZeroesPayload pins T20: JSON null must clear the whole
// option, not just its presence. A reused destination that decodes null and
// then a partial object must not merge the new value into a stale struct;
// the equivalent *T field starts from a freshly allocated zero value after
// a nil.
func TestJSONOptionNullZeroesPayload(t *testing.T) {
	text := ejectJSONReview(t, "json_option_stale", "package main\n\ntype Inner struct {\nN int `json:\"n\"`\nM int `json:\"m\"`\n}\n\ntype Outer struct {\nS Inner? `json:\"s\"`\n}\n")
	if !strings.Contains(text, "_logos_json.Zero(&_logos_v.S.Value)") {
		t.Fatalf("null option branch does not zero the payload:\n%s", text)
	}
}

// TestJSONOptionPayloadAddressable pins T21: the copied option payload is
// addressable, so encoding/json must see the payload's pointer-receiver
// MarshalJSON and MarshalText methods, exactly as it does for the
// equivalent *T field. A bare Value would box a copy that only carries
// the value method set.
func TestJSONOptionPayloadAddressable(t *testing.T) {
	text := ejectJSONReview(t, "json_option_addr", "package main\n\ntype MS string\n\nfunc (m *MS) MarshalJSON() ([]byte, error) { return []byte(`\"ptr\"`), nil }\n\ntype Holder struct {\nS MS? `json:\"s\"`\n}\n")
	if !strings.Contains(text, "MarshalField(&_logos_f0.Value)") {
		t.Fatalf("option payload is not marshaled through its address:\n%s", text)
	}
}

// TestJSONOptionNumberStringTag pins T24: a json.Number option field tagged
// `,string` must honor the tag exactly like the equivalent *json.Number
// field, quoting the number on marshal and unwrapping it on unmarshal.
func TestJSONOptionNumberStringTag(t *testing.T) {
	num := fakeJSONNumber()
	opt := &types2.Option{Elem: num}
	if !isQuotableForString(opt, jsonShape{kind: shapeFallback}) {
		t.Fatal("json.Number option payload is not quotable for `,string`")
	}
	g := &marshalGen{js: &jsonStruct{}, recv: "_logos_v"}
	f := &jsonField{goName: "N", key: "n", pos: 0, quoted: true, typ: opt, opt: num}
	c := g.optionCode(f)
	code := strings.Join(append(append(append([]string{}, c.pins...), c.pre...), c.emit...), "\n")
	if !strings.Contains(code, "MarshalField(&_logos_f0.Value)") || !strings.Contains(code, "'\"'") {
		t.Fatalf("quoted json.Number option does not emit a quoted payload:\n%s", code)
	}
	js := &jsonStruct{}
	lines := strings.Join(js.optionLines(f, "_logos_v.N"), "\n")
	if !strings.Contains(lines, "FallbackQ(&_logos_s, &_logos_v.N.Value)") {
		t.Fatalf("quoted json.Number option does not unwrap on decode:\n%s", lines)
	}
	if !strings.Contains(lines, "QuotedNull") || !strings.Contains(lines, "Zero(&_logos_v.N.Value)") {
		t.Fatalf("quoted json.Number option does not clear on null:\n%s", lines)
	}
}

// TestJSONNamedOptionWrapperMethods pins T23: a defined option type that
// declares its own JSON methods owns the wire format. The generated
// methods must dispatch to the wrapper instead of synthesizing the
// payload path, in both directions.
func TestJSONNamedOptionWrapperMethods(t *testing.T) {
	src := "package main\n\ntype MaybeInt int?\n\nfunc (m MaybeInt) MarshalJSON() ([]byte, error) { return []byte(`\"seven\"`), nil }\n\nfunc (m *MaybeInt) UnmarshalJSON(b []byte) error { return nil }\n\ntype Holder struct {\nM MaybeInt `json:\"m\"`\n}\n"
	text := ejectJSONReview(t, "json_option_wrapper", src)
	if !strings.Contains(text, "MarshalField(_logos_v.M)") {
		t.Fatalf("named option wrapper method is bypassed on marshal:\n%s", text)
	}
	if strings.Contains(text, "AppendInt") {
		t.Fatalf("named option payload is synthesized instead of dispatching to the wrapper:\n%s", text)
	}
	if !strings.Contains(text, "Fallback(&_logos_v.M)") {
		t.Fatalf("named option wrapper method is bypassed on unmarshal:\n%s", text)
	}
}

// TestJSONOptionScalarInWalkedStruct pins the scalar half of the walked
// generated-struct rule: when a composite option payload reaches a generated
// struct through the shared walk, a scalar option field inside must encode
// its payload alone, exactly like the generated field encoder. Before the
// fix the walk fell through to the structural option encoder and emitted
// the container envelope.
func TestJSONOptionScalarInWalkedStruct(t *testing.T) {
	text := ejectJSONReview(t, "json_option_walkscalar", "package main\n\ntype SMid struct {\nN int? `json:\"n\"`\n}\n\ntype STop struct {\nMid SMid? `json:\"mid\"`\n}\n")
	if !strings.Contains(text, ".N.Present") {
		t.Fatalf("walked scalar option field does not check presence at the edge:\n%s", text)
	}
	if strings.Contains(text, "\"Value\"") {
		t.Fatalf("walked scalar option field takes the container envelope:\n%s", text)
	}
}

// TestJSONOptionQuotedScalarInWalkedStruct pins the quoted half of the walked
// generated-struct rule: when a composite option payload reaches a generated
// struct through the shared walk, a scalar option field tagged `,string`
// must encode its payload alone with the quoted payload encoding, exactly
// like the generated field encoder. Before the fix the walk dropped the tag
// and emitted the bare payload.
func TestJSONOptionQuotedScalarInWalkedStruct(t *testing.T) {
	text := ejectJSONReview(t, "json_option_walkquoted", "package main\n\ntype QMid struct {\nN int? `json:\"n,string\"`\n}\n\ntype QTop struct {\nMid QMid? `json:\"mid\"`\n}\n")
	// The package root keeps its own generated MarshalJSON with the
	// correct quoted encoding, so scope the assertions to the shared
	// walk encoder for *QMid.
	walk := walkFuncContaining(t, text, "(*_logos_x).N.Present")
	if strings.Contains(walk, "\"Value\"") {
		t.Fatalf("walked quoted scalar option field takes the container envelope:\n%s", walk)
	}
	if !strings.Contains(walk, "'\"'") {
		t.Fatalf("walked quoted scalar option field does not quote its payload:\n%s", walk)
	}
}

// TestJSONOptionCustomScalarInWalkedStruct pins the custom-scalar half of
// the walked generated-struct rule: when a composite option payload reaches
// a generated struct through the shared walk, an option field whose scalar
// payload declares JSON methods must still encode its payload alone,
// dispatching the payload methods through the addressed payload exactly
// like the equivalent *T field. Before the fix the walk fell through to
// the structural option encoder and emitted the container envelope.
func TestJSONOptionCustomScalarInWalkedStruct(t *testing.T) {
	text := ejectJSONReview(t, "json_option_walkcustom", "package main\n\ntype Code string\n\nfunc (c *Code) MarshalJSON() ([]byte, error) { return []byte(`\"ok\"`), nil }\n\ntype CMid struct {\nCode Code? `json:\"code\"`\n}\n\ntype CTop struct {\nMid CMid? `json:\"mid\"`\n}\n")
	// The package root keeps its own generated MarshalJSON with the
	// correct payload path for Mid itself, so scope the assertions to
	// the shared walk encoder for *CMid.
	walk := walkFuncContaining(t, text, "(*_logos_x).Code.Present")
	if strings.Contains(walk, "\"Value\"") {
		t.Fatalf("walked custom scalar option field takes the container envelope:\n%s", walk)
	}
	if !strings.Contains(walk, "MarshalField(&(") {
		t.Fatalf("walked custom scalar option field does not dispatch through the addressed payload:\n%s", walk)
	}
}

// walkFuncContaining returns the ejected walk encoder function containing
// marker, so review tests can pin the shared walk encoding without
// matching the root generated method for the same type.
func walkFuncContaining(t *testing.T, text, marker string) string {
	t.Helper()
	at := strings.Index(text, marker)
	if at < 0 {
		t.Fatalf("walk encoder containing %q not found:\n%s", marker, text)
	}
	fn := strings.LastIndex(text[:at], "func ")
	if fn < 0 {
		t.Fatalf("walk encoder start not found:\n%s", text)
	}
	rest := text[fn:]
	if end := strings.Index(rest[len("func "):], "\nfunc "); end >= 0 {
		return rest[:len("func ")+end]
	}
	return rest
}
