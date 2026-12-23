// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package bindcmd

import (
	"fmt"
	"go/types"
)

type sequence struct {
	elem      types.Type
	variables string
	check     string
}

func bindable(named *types.Named) bool {
	obj := named.Obj()
	return obj.Exported() && obj.Pkg() != nil && named.TypeArgs().Len() == 0
}

func sequenceOf(t types.Type) (*sequence, error) {
	switch {
	case t == nil:
		return nil, nil
	case isNamed(t, "iter", "Seq"):
		elem := types.Unalias(t).(*types.Named).TypeArgs().At(0)
		return &sequence{elem: elem, variables: "v"}, nil
	case isNamed(t, "iter", "Seq2"):
		args := types.Unalias(t).(*types.Named).TypeArgs()
		if !isError(args.At(1)) {
			return nil, fmt.Errorf("only iter.Seq2[V, error] can be bound, not %s", t)
		}
		check := "if err != nil {\nemit(logosFail(err.Error()))\nreturn\n}\n"
		return &sequence{elem: args.At(0), variables: "v, err", check: check}, nil
	}
	return nil, nil
}
