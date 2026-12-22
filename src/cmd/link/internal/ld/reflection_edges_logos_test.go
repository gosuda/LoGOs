// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ld

import "testing"

func TestReflectionPayloadDependencyFlagSuffixes(t *testing.T) {
	const method = "main.Target.Alpha"
	const payload = "main.AlphaPayload"
	const toc = "TOC.main.AlphaPayload"
	const wrongTOC = "TOC.main.AlphaPayloadExtra"
	tests := []struct {
		name    string
		dumpdep string
		want    bool
	}{
		{
			name:    "direct",
			dumpdep: "\n" + method + " <ReflectMethod> -> " + payload + " <UsedInIface>\n",
			want:    true,
		},
		{
			name: "two_hop",
			dumpdep: "\n" + method + " <ReflectMethod> -> " + toc + " <UsedInIface>\n" +
				toc + " <UsedInIface> -> " + payload + " <UsedInIface>\n",
			want: true,
		},
		{
			name:    "same_prefix_method",
			dumpdep: "\nmain.Target.AlphaExtra <ReflectMethod> -> " + payload + " <UsedInIface>\n",
			want:    false,
		},
		{
			name:    "same_prefix_payload",
			dumpdep: "\n" + method + " <ReflectMethod> -> main.AlphaPayloadExtra <UsedInIface>\n",
			want:    false,
		},
		{
			name:    "unrelated_source",
			dumpdep: "\nmain.Target.Beta <ReflectMethod> -> " + payload + " <UsedInIface>\n",
			want:    false,
		},
		{
			name: "wrong_toc",
			dumpdep: "\n" + method + " <ReflectMethod> -> " + wrongTOC + " <UsedInIface>\n" +
				wrongTOC + " <UsedInIface> -> " + payload + " <UsedInIface>\n",
			want: false,
		},
	}
	for _, tc := range tests {
		if got := reflectionPayloadDependency([]byte(tc.dumpdep), method, payload); got != tc.want {
			t.Errorf("%s: reflectionPayloadDependency(%q) = %t, want %t", tc.name, tc.dumpdep, got, tc.want)
		}
	}
}
