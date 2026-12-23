// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package gc

import (
	"cmd/compile/internal/base"
	"fmt"
	"os"
)

func notifyExport(writtenOutput string) {
	base.ExitIfErrors()
	f, err := os.OpenFile(base.Flag.ExportPipe, exportPipeOpenFlags, 0)
	if err == nil {
		var fi os.FileInfo
		fi, err = f.Stat()
		if err == nil && fi.Mode()&os.ModeNamedPipe == 0 {
			err = fmt.Errorf("not a named pipe")
		}
		if err == nil {
			_, err = f.Write([]byte{'\n'})
		}
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
	}
	if err != nil {
		base.FlushErrors()
		fmt.Fprintf(os.Stderr, "can't signal export pipe %s: %v\n", base.Flag.ExportPipe, err)
		// ErrorExit removes only LowerO, so also remove writtenOutput.
		// writtenOutput is removed only when the caller already wrote
		// it (late signal); the early signal passes "" so a
		// pre-existing LinkObj is preserved.
		if writtenOutput != "" {
			os.Remove(writtenOutput)
		}
		base.ErrorExit()
	}
}
