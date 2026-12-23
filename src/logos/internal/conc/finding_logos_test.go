// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package conc

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestFindingPipeWriter(t *testing.T) {
	var input struct {
		Message string
		Files   []string
		Bytes   int
	}
	request := os.Getenv("LOGOS_TEST_PIPE_FINDING")
	if request == "" {
		return
	}
	if err := json.Unmarshal([]byte(request), &input); err != nil {
		t.Fatal(err)
	}
	t.Setenv(SinkEnv, "")
	roles := map[int][]string{1: {"blocked"}, 2: {"blocked", "spawn"}, 4: {"blocked", "waiting", "holding", "spawn"}}[len(input.Files)]
	f := finding{rule: "conc::group_child_stalled", message: input.Message, hint: "cancel"}
	for i, file := range input.Files {
		f.positions = append(f.positions, position{file: file, line: 6 + i, role: roles[i]})
	}
	if input.Bytes != 0 {
		prefix := `{"rule":"conc::group_child_stalled","message":"` + input.Message + `","positions":[{"file":`
		file, err := json.Marshal(input.Files[0])
		if err != nil {
			t.Fatal(err)
		}
		suffix := `,"line":6,"role":"blocked"}],"fix":{"hint":"cancel"},"pid":` + strconv.Itoa(os.Getpid()) + "}\n"
		f.positions[0].file += strings.Repeat("x", input.Bytes-len(prefix)-len(file)-len(suffix))
	}
	write(f)
}
