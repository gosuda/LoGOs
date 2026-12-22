// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package cache

import (
	"bytes"
	"encoding/binary"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"testing"
	"time"
)

type sweptReplay struct {
	Policy      string
	BudgetGiB   int
	Asset       bool
	Hits        int
	HitsAfter20 int
	PeakBytes   int64
	BudgetBytes int64
}

func replaySweptTrace(t *testing.T, result *sweptReplay, store func(*DiskCache, ActionID, io.ReadSeeker) (OutputID, int64, error)) {
	t.Helper()
	const assetUnits = 16
	dir := t.TempDir()
	result.BudgetBytes = int64(result.BudgetGiB) << 30 / traceOutputBytes * sweepUnit
	at := sweepEpoch
	var c *DiskCache
	put := func(key int, size int) {
		data := make([]byte, size)
		binary.BigEndian.PutUint64(data, uint64(key))
		if _, _, err := store(c, traceActionID(key), bytes.NewReader(data)); err != nil && !errors.Is(err, ErrSkipped) {
			t.Fatal(err)
		}
	}
	endRound := func() {
		c.finishReuseSweep()
		c.releaseSweepLease()
		var retained int64
		if err := listManagedFiles(dir, func(f managedFile) { retained += f.size.logical }); err != nil {
			t.Fatal(err)
		}
		result.PeakBytes = max(result.PeakBytes, retained)
	}
	admissionTrace(20, func(r admissionRequest) {
		if (r.number-1)%40 == 0 {
			if c != nil {
				endRound()
			}
			at = at.Add(8 * time.Hour)
			c = sweepCommand(t, dir, at, result.BudgetBytes)
			c.freeSpace.customLimits = true
			if !c.configureOptionalBudgetTrial(result.BudgetBytes, 0, logicalManaged(dir)) {
				t.Fatal("configureOptionalBudgetTrial = false")
			}
			if result.Asset {
				put(1<<20+r.number, assetUnits*sweepPayload)
			}
		}
		if _, _, err := GetFile(c, traceActionID(r.key)); err == nil {
			result.Hits++
			if r.number > 800 {
				result.HitsAfter20++
			}
			return
		}
		put(r.key, sweepPayload)
	})
	endRound()
}

func TestSweptAdmissionTrace(t *testing.T) {
	if testing.Short() {
		t.Skip("replays 1600 requests per budget")
	}
	const unswept = 1216
	var results []sweptReplay
	for _, gib := range []int{2, 6, 16, 32} {
		for _, run := range []struct {
			policy string
			asset  bool
			store  func(*DiskCache, ActionID, io.ReadSeeker) (OutputID, int64, error)
		}{
			{"sweep", false, (*DiskCache).Put},
			{"sweep+admission", false, (*DiskCache).PutOptional},
			{"sweep", true, (*DiskCache).Put},
		} {
			r := sweptReplay{Policy: run.policy, BudgetGiB: gib, Asset: run.asset}
			t.Run(fmt.Sprintf("%s/%dGiB/asset=%t", r.Policy, gib, r.Asset), func(t *testing.T) {
				replaySweptTrace(t, &r, run.store)
				switch {
				case run.policy == "sweep":
					if r.Hits != unswept {
						t.Errorf("hits = %d, want %d: the sweep removed an entry the trace reused", r.Hits, unswept)
					}
					if gib >= 16 && r.PeakBytes > r.BudgetBytes/10*9 {
						t.Errorf("peak = %d, want at most the trigger of budget %d", r.PeakBytes, r.BudgetBytes)
					}
				default:
					if r.PeakBytes > r.BudgetBytes {
						t.Errorf("peak = %d exceeds budget %d", r.PeakBytes, r.BudgetBytes)
					}
					if r.Hits > unswept || r.HitsAfter20 == 0 {
						t.Errorf("hits = %d, after branch switch %d; want at most %d and a second working set that earns space", r.Hits, r.HitsAfter20, unswept)
					}
				}
			})
			results = append(results, r)
		}
	}
	report, err := json.Marshal(results)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%s", report)
}
