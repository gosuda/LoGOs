// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package noder

import (
	"cmd/compile/internal/types"
	"cmd/internal/src"
	"slices"
	"testing"
)

func TestShapeWrapperRequests(t *testing.T) {
	need, have := needWrapperTypes, haveWrapperTypes
	defer func() { needWrapperTypes, haveWrapperTypes = need, have }()
	needWrapperTypes, haveWrapperTypes = nil, nil

	shape := types.NewStruct(nil)
	shape.SetIsShape(true)
	shape.SetHasShape(true)
	outer := func(arg *types.Type) *types.Type {
		value := types.NewField(src.NoXPos, &types.Sym{Name: "Value"}, types.NewStruct(nil))
		pointer := types.NewField(src.NoXPos, &types.Sym{Name: "Pointer"}, types.NewPtr(types.NewStruct(nil)))
		value.Embedded, pointer.Embedded = 1, 1
		return types.NewStruct([]*types.Field{value, pointer, types.NewField(src.NoXPos, nil, arg)})
	}
	concrete, shaped := outer(types.NewStruct(nil)), outer(shape)
	result := types.NewField(src.NoXPos, nil, shape)
	get := types.NewSignature(types.FakeRecv(), nil, []*types.Field{result})
	iface := types.NewInterface([]*types.Field{types.NewField(src.NoXPos, &types.Sym{Name: "Get"}, get)})

	local := reader{p: localPkgReader}
	imported := reader{p: new(pkgReader)}
	for _, typ := range []*types.Type{concrete, shaped, iface} {
		local.needWrapper(typ)
		imported.needWrapper(typ)
	}
	want := []*types.Type{concrete, iface}
	for name, got := range map[string][]*types.Type{"local": needWrapperTypes, "imported": haveWrapperTypes} {
		if !slices.Equal(got, want) {
			t.Errorf("%s: got %d requests (concrete %t, shaped struct %t, shaped interface %t); want just the concrete struct and shaped interface", name, len(got), slices.Contains(got, concrete), slices.Contains(got, shaped), slices.Contains(got, iface))
		}
	}
}
