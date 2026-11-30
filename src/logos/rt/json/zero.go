// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package json

// Zero resets the value pointed at by p to its type's zero value. The
// generated option decoder calls it when JSON null clears an option
// payload, so a reused destination does not merge the next present value
// into a stale struct: the equivalent *T field starts from a freshly
// allocated zero value after a nil.
func Zero[T any](p *T) {
	var z T
	*p = z
}
