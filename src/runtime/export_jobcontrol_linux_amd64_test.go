// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package runtime

import "internal/abi"

// InstallOneShotForTest uses a leaf assembly routine that takes no arguments,
// touches no Go state and returns using the host ABI.
func InstallOneShotForTest(sig uint32) sigactiont {
	const saResetHand = 0x80000000
	const saNoDefer = 0x40000000
	sa := sigactiont{
		sa_handler:  abi.FuncPCABI0(osyield),
		sa_flags:    _SA_RESTORER | _SA_ONSTACK | saResetHand | saNoDefer,
		sa_restorer: abi.FuncPCABI0(sigreturn__sigaction),
	}
	var old sigactiont
	sysSigaction(sig, &sa, &old)
	return old
}

func RestoreSignalForTest(sig uint32, old sigactiont) {
	sysSigaction(sig, &old, nil)
}

func IsDefaultForTest(sig uint32) bool {
	var sa sigactiont
	sysSigaction(sig, nil, &sa)
	return sa.sa_handler == _SIG_DFL
}
