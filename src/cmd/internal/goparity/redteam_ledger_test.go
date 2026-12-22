// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package goparity

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var ledgerStatuses = []string{"planned", "tested", "satisfied upstream", "blocked"}

var ledgerPaths = regexp.MustCompile(`(?:src|test|lib)/[A-Za-z0-9_./+-]*[A-Za-z0-9_]`)

var ledgerAttack = regexp.MustCompile(`\bgoparity AT-([0-9]+)\b`)

type ledgerRow struct {
	id     string
	attack string
	test   string
	status string
}

func ledgerRows(t *testing.T) []ledgerRow {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(forkGoroot(), "logos-doc", "REDTEAM.md"))
	if err != nil {
		t.Fatal(err)
	}
	var rows []ledgerRow
	for line := range strings.SplitSeq(string(data), "\n") {
		if !strings.HasPrefix(line, "| #") {
			continue
		}
		body, _ := strings.CutPrefix(line, "| ")
		body, _ = strings.CutSuffix(body, " |")
		cells := strings.Split(body, " | ")
		if len(cells) != 5 {
			t.Errorf("ledger row has %d cells, want 5: %.60s", len(cells), line)
			continue
		}
		rows = append(rows, ledgerRow{id: cells[0], attack: cells[1], test: cells[3], status: cells[4]})
	}
	if len(rows) == 0 {
		t.Fatal("logos-doc/REDTEAM.md holds no attack rows")
	}
	return rows
}

func ledgerPathExists(p string) bool {
	full := filepath.Join(forkGoroot(), filepath.FromSlash(p))
	if _, err := os.Stat(full); err == nil {
		return true
	}
	matches, err := filepath.Glob(full + ".*")
	return err == nil && len(matches) > 0
}

func checkLedgerIDs(rows []ledgerRow) error {
	seen := make(map[string]ledgerRow, len(rows))
	for _, r := range rows {
		if _, ok := seen[r.id]; ok {
			return fmt.Errorf("%s appears twice", r.id)
		}
		seen[r.id] = r
	}
	for _, required := range []struct{ id, attack string }{{"#216", "13"}, {"#217", "15"}, {"#218", "20"}, {"#226", "22"}} {
		r, ok := seen[required.id]
		if !ok {
			return fmt.Errorf("missing required ledger row %s", required.id)
		}
		if r.status != "blocked" && r.status != "tested" {
			return fmt.Errorf("%s: got status %q, want blocked or tested", r.id, r.status)
		}
		if m := ledgerAttack.FindStringSubmatch(r.attack); m == nil || m[1] != required.attack || strings.Count(r.attack, "AT-") != 1 {
			return fmt.Errorf("%s: want exactly one goparity AT-%s in attack %q", r.id, required.attack, r.attack)
		}
	}
	return nil
}

func TestRedteamLedgerRows(t *testing.T) {
	rows := ledgerRows(t)
	if err := checkLedgerIDs(rows); err != nil {
		t.Error(err)
	}
	for _, r := range rows {
		if !slices.Contains(ledgerStatuses, r.status) {
			t.Errorf("%s: status %q is not one of %v", r.id, r.status, ledgerStatuses)
			continue
		}
		switch r.status {
		case "tested", "satisfied upstream":
			paths := ledgerPaths.FindAllString(r.test, -1)
			if len(paths) == 0 {
				t.Errorf("%s: a %s row names no proving test path", r.id, r.status)
			}
			for _, p := range paths {
				if !ledgerPathExists(p) {
					t.Errorf("%s: proving test %s does not exist", r.id, p)
				}
			}
		case "blocked":
			for _, want := range []string{"Mechanism:", "Gate:"} {
				if !strings.Contains(r.test, want) {
					t.Errorf("%s: a blocked row lacks %q", r.id, want)
				}
			}
		}
	}
}

func TestRedteamLedgerRequiredRows(t *testing.T) {
	rows := []ledgerRow{
		{id: "#216", attack: "goparity AT-13", status: "tested"},
		{id: "#217", attack: "goparity AT-15", status: "blocked"},
		{id: "#218", attack: "goparity AT-20", status: "tested"},
		{id: "#226", attack: "goparity AT-22", status: "blocked"},
	}
	if err := checkLedgerIDs(rows); err != nil {
		t.Errorf("checkLedgerIDs(synthetic rows) = %v, want nil", err)
	}
	checkErr := func(name string, got []ledgerRow, id string) {
		t.Helper()
		err := checkLedgerIDs(got)
		if err == nil {
			t.Errorf("%s: checkLedgerIDs = nil, want error mentioning %s", name, id)
			return
		}
		if !strings.Contains(err.Error(), id) {
			t.Errorf("%s: checkLedgerIDs error %v does not mention %s", name, err, id)
		}
	}
	for i, r := range rows {
		omitted := slices.Concat(rows[:i], rows[i+1:])
		checkErr(fmt.Sprintf("omitting %s", r.id), omitted, r.id)

		duplicated := append(slices.Clone(rows), r)
		checkErr(fmt.Sprintf("duplicating %s", r.id), duplicated, r.id)

		for _, attack := range []string{"", "goparity AT-02", rows[(i+1)%len(rows)].attack, r.attack + ", now goparity AT-02", r.attack + " " + r.attack, r.attack + " or AT-02", r.attack + ", " + strings.TrimPrefix(r.attack, "goparity "), r.attack + "suffix", "not" + r.attack} {
			swapped := slices.Clone(rows)
			swapped[i].attack = attack
			checkErr(fmt.Sprintf("replacing %s attack with %q", r.id, attack), swapped, r.id)
		}

		for _, status := range []string{"planned", "satisfied upstream", "unknown"} {
			replaced := slices.Clone(rows)
			replaced[i].status = status
			checkErr(fmt.Sprintf("replacing %s status with %s", r.id, status), replaced, r.id)
		}
	}
}

func TestRedteamLedgerRelease(t *testing.T) {
	if !*releaseFlag {
		t.Skip("only the release tier needs a ledger with no planned row")
	}
	for _, r := range ledgerRows(t) {
		if r.status == "planned" {
			t.Errorf("%s is planned: a release holds no planned row", r.id)
		}
	}
}
