// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

import test from "node:test";
import assert from "node:assert/strict";
import { mkdtemp, readdir, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { schedule, summarizeControl, summarizeOrder, summarizePhases } from "./order-diagnostic.mjs";
import { loadCampaign, retainedCampaign } from "./retained.mjs";

const phases = ["baseline", "candidate", "integration"];

test("schedule balances warmup positions and runs all six orders in each measured half", () => {
  const entries = schedule();
  assert.equal(entries.length, 45);
  const orders = [];
  for (let i = 0; i < 15; i++) {
    const kind = i < 3 ? "warmup" : "measured";
    const block = i < 3 ? i + 1 : i - 2;
    const order = entries.slice(3 * i, 3 * i + 3).map((entry, j) => {
      assert.equal(entry.kind, kind);
      assert.equal(entry.block, block);
      assert.equal(entry.position, j + 1);
      return entry.phase;
    });
    assert.deepEqual(new Set(order), new Set(phases));
    assert.notDeepEqual(order, orders.at(-1));
    orders.push(order);
  }
  for (const position of [0, 1, 2]) {
    assert.deepEqual(new Set(orders.slice(0, 3).map((order) => order[position])), new Set(phases));
  }
  for (const start of [3, 9]) {
    assert.equal(new Set(orders.slice(start, start + 6).map((order) => order.join(","))).size, 6);
  }
});

test("summarizeOrder excludes warmups and keeps both medians separate by phase and position", () => {
  const runs = schedule();
  const offsets = [[999, 999], [20, 4], [2, 30], [5, 1], [1, 8]];
  const records = [];
  const expected = [];
  for (const [p, phase] of phases.entries()) {
    for (const position of [1, 2, 3]) {
      const ns = 100 * p + 10 * position;
      const wall = 10 * position + p;
      expected.push({ phase, position, samples: 4, medianNs: ns + 3.5, medianWallSeconds: wall + 6 });
      const cell = runs.filter((r) => r.phase === phase && r.position === position);
      for (const [i, run] of cell.entries()) {
        const [nsOffset, wallOffset] = offsets[i];
        records.push({ ...run, nanoseconds: ns + nsOffset, wallSeconds: wall + wallOffset });
      }
    }
  }
  const shuffled = records.map((_, i) => records[(i * 7) % records.length]);
  const rows = summarizeOrder(shuffled);
  assert.equal(rows.length, 9);
  assert.deepEqual(new Set(rows), new Set(expected));
});

test("loadCampaign rejects a digest mismatch before extracting anything", async (t) => {
  const root = await mkdtemp(join(tmpdir(), "logos-order-diagnostic-"));
  t.after(() => rm(root, { recursive: true, force: true }));
  const archive = join(root, "archive.zip");
  const scratch = await mkdtemp(join(root, "scratch-"));
  await writeFile(archive, "not a ZIP");
  await assert.rejects(loadCampaign(archive, scratch), /sha-?256|digest/i);
  assert.deepEqual(await readdir(scratch), []);
});

test("archive digest selects the source revision and rejected rows together", () => {
  const checks = [
    ["e144f950667cc56d922759d45c69ad32fa476994eec15e2f9bc69ad079046177",
      18002155770, "8a2c6dbb", ["Nocallback", "LateContract", "SpanLookup"]],
    ["eea3567f45a6689de60bc7f7f447d55c1afc8fe13a2259ec1af49d642d70ce77",
      18096437079, "c0f3f94d", ["Nocallback", "LateContract"]],
    ["37cb7a24dac18f6b8d21f66ccc83a705a9dadf9b8c671f74b1228f092c2a72ea",
      18099504021, "df690b07", ["SpanLookup"]],
    ["4b752623cf8f49b3c25e6ceb96910be23aa044bd486720f175a0b8819770cd89",
      18190726089, "787d068e", ["Nocallback", "LateContract", "SpanLookup", "PointerFreeAddress"]],
    ["00605ce547d07f4e961ea3efdbcc2ca39aee6c63f327b3733316ac9d972b2835",
      18190805555, "01c7de7e", ["Nocallback"]],
  ];
  for (const [digest, artifact, head, rows] of checks) {
    const campaign = retainedCampaign(digest);
    assert.equal(campaign.artifact, artifact);
    assert.equal(campaign.revision.slice(0, 8), head);
    assert.deepEqual(campaign.rejected.map((name) => name.slice("BenchmarkCgoOpt".length)), rows);
    assert.throws(() => retainedCampaign(digest.slice(0, 63)), /SHA-256/);
  }
});

test("phase medians exclude warmups and reject missing samples", () => {
  const samples = schedule().map((entry) => {
    const value = entry.kind === "warmup" ? 999 : 100 * phases.indexOf(entry.phase) + entry.block;
    return { ...entry, nanoseconds: value, wallSeconds: value / 2 };
  });
  assert.deepEqual(summarizePhases(samples), phases.map((phase, i) =>
    ({ phase, samples: 12, medianNs: 100 * i + 6.5, medianWallSeconds: 50 * i + 3.25 })));
  assert.throws(() => summarizePhases(samples.slice(0, -1)), /incomplete/);
});

test("identical builds are paired by block even when order and absolute times change", () => {
  // The difference of phase medians is -3.5, but the median paired delta is +1.5.
  const offsets = [1, -5, -3, -1, 0, -9, 2, 3, 3, 4, 5, 6];
  const samples = schedule().map((entry) => {
    const offset = entry.phase === "candidate" ? offsets[entry.block - 1] : 0;
    return { ...entry, nanoseconds: entry.kind === "warmup" ? 999 : 10 * entry.block + offset };
  });
  const shuffled = samples.map((_, i) => samples[(i * 7) % samples.length]);
  assert.deepEqual(summarizeControl(shuffled), {
    pairs: 12, medianDeltaNs: 1.5, medianAbsoluteDeltaNs: 3,
    signs: { positive: 7, negative: 4, zero: 1 },
  });
  const measured = samples.filter((s) => s.kind === "measured");
  const missing = measured.filter((s) => s.block !== 12);
  assert.throws(() => summarizeControl(missing), /incomplete/);
  const duplicate = measured.map((s) => s.block === 12 ? { ...s, block: 1 } : s);
  assert.throws(() => summarizeControl(duplicate), /duplicate/);
  const unmatched = measured.filter((s) => s.phase !== "integration" || s.block !== 1);
  assert.throws(() => summarizeControl(unmatched), /equal|incomplete/);
  const shifted = measured.map((s) => ({ ...s, block: s.block + 1 }));
  assert.throws(() => summarizeControl(shifted), /block/);
});
