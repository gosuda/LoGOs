// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package rt

import (
	"context"
	"internal/testenv"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
)

func groupUsePanic(use func()) (p any) {
	defer func() { p = recover() }()
	use()
	return nil
}

func TestZeroGroupSubmission(t *testing.T) {
	for name, submit := range map[string]func(*Group, func(context.Context) error){
		"Go":       (*Group).Go,
		"GoNested": (*Group).GoNested,
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var g Group
				p := groupUsePanic(func() {
					submit(&g, func(context.Context) error {
						t.Error("zero Group ran a child")
						return nil
					})
				})
				synctest.Wait()
				if p != "logos: Group used without NewGroup" {
					t.Errorf("recovered %v, want the NewGroup panic", p)
				}
			})
		})
	}
}

func TestCopiedGroupOwnership(t *testing.T) {
	const child = "LOGOS_TEST_COPIED_GROUP"
	if os.Getenv(child) != "1" {
		testenv.MustHaveExec(t)
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestCopiedGroupOwnership$")
		cmd.Env = append(os.Environ(), child+"=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("copied Group subprocess: %v\n%s", err, out)
		}
		return
	}
	for _, method := range []string{"Go", "GoNested", "Wait", "WaitContext"} {
		t.Run(method, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				owner, ctx := NewGroup(context.Background(), 1)
				var other Group
				reflect.ValueOf(&other).Elem().Set(reflect.ValueOf(owner).Elem())
				badChild := func(context.Context) error {
					t.Error("copied Group ran a child")
					return nil
				}
				p := groupUsePanic(func() {
					switch method {
					case "Go":
						other.Go(badChild)
					case "GoNested":
						other.GoNested(badChild)
					case "Wait":
						other.Wait()
					case "WaitContext":
						other.WaitContext(context.Background())
					}
				})
				synctest.Wait()
				if msg, _ := p.(string); !strings.Contains(msg, "Group") {
					t.Errorf("recovered %v, want a Group misuse diagnostic", p)
				}
				if ctx.Err() != nil {
					t.Fatal("copy canceled the original group")
				}
				owner.Go(func(context.Context) error { return errGroupFirst })
				if err := owner.Wait(); err != errGroupFirst {
					t.Fatalf("original Wait = %v, want %v", err, errGroupFirst)
				}
				if p := groupUsePanic(func() { owner.Wait() }); p != "logos: Group.Wait called twice" {
					t.Errorf("second original Wait recovered %v", p)
				}
			})
		})
	}
}
