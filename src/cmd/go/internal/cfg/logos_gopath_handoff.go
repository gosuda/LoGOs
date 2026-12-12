// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package cfg

// explicitGOPATH records whether GOPATH was set in the process
// environment or in an env file at startup. invoke later writes the
// resolved GOPATH into the process environment, so a later Getenv cannot
// tell a default from a setting.
var explicitGOPATH = Getenv("GOPATH") != ""

// LogosGOPATHEnv returns the implicit GOPATH passed to user programs in
// LoGOs language mode. An explicit value already reaches those programs
// through the original environment or the user env file.
func LogosGOPATHEnv() []string {
	if !Logos || explicitGOPATH || BuildContext.GOPATH == "" {
		return nil
	}
	return []string{"GOPATH=" + BuildContext.GOPATH}
}
