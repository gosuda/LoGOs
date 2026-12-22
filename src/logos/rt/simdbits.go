// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package rt

import "math"

func Float32Bits[T ~float32](v T) uint32 {
	return math.Float32bits(float32(v))
}

func Float64Bits[T ~float64](v T) uint64 {
	return math.Float64bits(float64(v))
}

func Float32FromBits[T ~float32](v T, bits uint32) T {
	return T(math.Float32frombits(bits))
}

func Float64FromBits[T ~float64](v T, bits uint64) T {
	return T(math.Float64frombits(bits))
}
