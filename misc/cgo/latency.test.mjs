// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

import test from "node:test";
import assert from "node:assert/strict";
import { summarize, paired, classify, parseBenchLine, parseCpus, runPerfDiagnostic } from "./latency.mjs";
import { mkdtempSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { run } from "./common.mjs";

const sample = (nanoseconds, index) => ({ index, nanoseconds });

function compare(baseline, candidate) {
  const stats = {
    baseline: summarize(baseline),
    candidate: summarize(candidate),
  };
  return classify(stats, paired(baseline.map(sample), candidate.map(sample)));
}

const rounded = (values) => values.map((value) => Math.round(value * 1e9) / 1e9);

test("summarize reports distribution statistics and keeps every sample", () => {
  const stats = summarize([3, 1, 2, 4]);
  assert.equal(stats.samples, 4);
  assert.equal(stats.median, 2.5);
  assert.equal(stats.minimum, 1);
  assert.equal(stats.maximum, 4);
  assert.ok(Math.abs(stats.mean - 2.5) < 1e-12);
  assert.ok(Math.abs(stats.standardDeviation - Math.sqrt(1.6666666666666667)) < 1e-12);
  assert.equal(stats.noise, stats.standardDeviation / stats.median);
});

test("summarize rejects empty or invalid samples", () => {
  assert.throws(() => summarize([]), /no samples/);
  assert.throws(() => summarize([1, NaN, 2]), /finite and positive/);
  assert.throws(() => summarize([1, 0, 2]), /finite and positive/);
});

test("summarize flags MAD outliers without dropping them", () => {
  const stats = summarize([2, 2.1, 1.9, 2.05, 2.15, 50]);
  assert.equal(stats.samples, 6);
  assert.equal(stats.outliers.length, 1);
  assert.equal(stats.outliers[0].index, 5);
  assert.equal(stats.outliers[0].value, 50);
});

test("paired zips samples by index and reports the difference distribution", () => {
  const result = paired([
    sample(2.0, 0), sample(2.2, 1), sample(2.1, 2),
  ], [
    sample(1.9, 0), sample(2.0, 1), sample(2.0, 2),
  ]);
  assert.equal(result.pairs, 3);
  assert.deepEqual(rounded(result.differences.map((d) => d.value)), [0.1, 0.2, 0.1]);
  assert.ok(Math.abs(result.medianDifference - 0.1) < 1e-12);
  assert.ok(Math.abs(result.confidenceInterval95[0] - (-0.303 / 30)) < 1e-12);
  assert.ok(Math.abs(result.confidenceInterval95[1] - (8.303 / 30)) < 1e-12);
  assert.ok(result.standardDeviation > 0);
  assert.deepEqual(result.signs, { positive: 3, negative: 0, zero: 0 });
});

test("paired orders samples by index, not arrival order", () => {
  const result = paired([
    sample(2.2, 1), sample(2.0, 0),
  ], [
    sample(1.9, 0), sample(2.0, 1),
  ]);
  assert.deepEqual(rounded(result.differences.map((d) => d.value)), [0.1, 0.2]);
});

test("paired rejects duplicate or unmatched pair indices", () => {
  const complete = [sample(32, 0), sample(34, 1)];
  const duplicate = [sample(31, 0), sample(32, 0)];
  assert.throws(() => paired(complete, [sample(31, 0), sample(32, 2)]), /index/);
  assert.throws(() => paired(duplicate, duplicate), /index/);
});

test("paired uses benchmark ns/op, not process duration or start order", () => {
  const off = parseBenchLine("BenchmarkCgoOptNocallback 50000000 32 ns/op 0 B/op 0 allocs/op", 50000000);
  const on = parseBenchLine("BenchmarkCgoOptNocallback 50000000 29 ns/op 0 B/op 0 allocs/op", 50000000);
  assert.equal(off.usefulSeconds, 1.6);
  assert.equal(on.usefulSeconds, 1.45);
  const diff = paired([0, 1].map((index) => ({ ...off, index, wallSeconds: 1.7 })),
    [0, 1].map((index) => ({ ...on, index, wallSeconds: 2.0 })));
  assert.deepEqual(diff.confidenceInterval95, [3, 3]);
  assert.equal(diff.medianDifference, 3);
});

test("paired accepts zero and negative differences", () => {
  const result = paired([
    sample(2.0, 0), sample(2.0, 1),
  ], [
    sample(2.1, 0), sample(2.0, 1),
  ]);
  assert.equal(rounded([result.medianDifference])[0], -0.05);
  assert.deepEqual(result.signs, { positive: 0, negative: 1, zero: 1 });
});

test("classify admits exactly 20% sample SD / median but blocks either side above it", () => {
  const flat = [1, 1, 1];
  const limit = [8, 10, 12];
  const noisy = [7, 10, 13];
  assert.equal(compare(limit, flat).status, "conclusive-candidate-faster");
  for (const [baseline, candidate, side] of [[noisy, flat, "baseline"], [flat, noisy, "candidate"]]) {
    const verdict = compare(baseline, candidate);
    assert.equal(verdict.status, "noise-blocked");
    assert.deepEqual(verdict.noiseBlocked, [side]);
  }
});

test("classify rejects a constant gain inside the spread of either build", () => {
  const baseline = [29, 32, 35];
  for (const gain of [1, 3]) {
    const candidate = baseline.map((value) => value - gain);
    assert.equal(compare(baseline, candidate).status, "inconclusive-difference-within-noise");
    assert.equal(compare(candidate, baseline).status, "inconclusive-difference-within-noise");
  }
});

test("classify reports inconclusive when the paired difference spans zero", () => {
  const baseline = [2.0, 2.2, 1.9, 2.1, 2.0, 2.3, 1.8, 2.05, 2.15, 1.95];
  const candidate = [2.0, 1.9, 2.1, 1.95, 2.1, 1.85, 2.2, 1.9, 2.0, 2.15];
  const stats = { baseline: summarize(baseline), candidate: summarize(candidate) };
  const diff = paired(baseline.map((v, i) => sample(v, i)),
    candidate.map((v, i) => sample(v, i)));
  const verdict = classify(stats, diff);
  assert.equal(verdict.status, "inconclusive-difference-within-noise");
});

test("classify requires the entire interval to clear the larger build SD", () => {
  const flat = [100, 100, 100];
  const varying = [98, 99, 98];
  assert.equal(compare(flat, varying).status, "inconclusive-difference-within-noise");
  assert.equal(compare(varying, flat).status, "inconclusive-difference-within-noise");
});

test("classify cannot overlook a reversed pair even when the mean clears the noise", () => {
  const flat = Array(10).fill(100);
  const varying = [...Array(9).fill(90), 101];
  assert.equal(compare(flat, varying).status, "inconclusive-difference-within-noise");
  assert.equal(compare(varying, flat).status, "inconclusive-difference-within-noise");
});

test("classify reports a conclusive direction only on a consistent significant difference", () => {
  const baseline = Array.from({ length: 10 }, (_, i) => 2.0 + (i % 3) * 0.02);
  const candidate = baseline.map((v, i) => v - 0.2 - (i % 3) * 0.005);
  const faster = compare(baseline, candidate);
  const slower = compare(candidate, baseline);
  assert.equal(faster.status, "conclusive-candidate-faster");
  assert.equal(slower.status, "conclusive-baseline-faster");
  assert.ok(Math.abs(faster.medianDifference - 0.205) < 1e-9);
  assert.ok(Math.abs(slower.medianDifference + 0.205) < 1e-9);
});

test("classify requires equal sample counts", () => {
  assert.throws(() => paired(
    [sample(2, 0), sample(2.1, 1), sample(1.9, 2)],
    [sample(2, 0), sample(2.1, 1)]), /equal|same|match|differ|unequal|different/i);
  const stats = { baseline: summarize([2, 2.1, 1.9, 2]), candidate: summarize([2, 2.1, 1.9]) };
  const diff = paired([sample(2, 0), sample(2, 1)], [sample(1, 0), sample(1, 1)]);
  assert.equal(classify(stats, diff).status, "blocked");
  assert.equal(classify({ baseline: stats.baseline, candidate: stats.baseline }, diff).status, "blocked");
  assert.equal(compare([2], [1]).status, "blocked");
});

test("parseBenchLine extracts the exact benchmark row", () => {
  const row = parseBenchLine(
    "BenchmarkCgoOptNocallback 100000000 32.59 ns/op 0 B/op 0 allocs/op", 100000000);
  assert.equal(row.name, "BenchmarkCgoOptNocallback");
  assert.equal(row.iterations, 100000000);
  assert.equal(row.nanoseconds, 32.59);
  assert.equal(row.bytes, 0);
  assert.equal(row.allocations, 0);
});

test("parseBenchLine rejects other benchmarks, wrong work, and missing metrics", () => {
  assert.throws(() => parseBenchLine(
    "BenchmarkCgoOptLateContract-16 10 30 ns/op 0 B/op 0 allocs/op", 10), /exact benchmark/);
  assert.throws(() => parseBenchLine(
    "BenchmarkCgoOptNocallback 11 30 ns/op 0 B/op 0 allocs/op", 10), /work count/);
  assert.throws(() => parseBenchLine(
    "BenchmarkCgoOptNocallback 10 30 ns/op 0 B/op", 10), /metric/);
  assert.throws(() => parseBenchLine(
    "BenchmarkCgoOptNocallback-16 10 30 ns/op 0 B/op 0 allocs/op", 10), /GOMAXPROCS/);
  const row = "BenchmarkCgoOptNocallback 10 30 ns/op 0 B/op 0 allocs/op";
  assert.throws(() => parseBenchLine(row + "\n" + row, 10), /exact benchmark/);
  assert.throws(() => parseBenchLine("", 10), /exact benchmark/);
});

test("parseCpus accepts indices and ranges and rejects malformed specs", () => {
  assert.deepEqual(parseCpus("0"), [0]);
  assert.deepEqual(parseCpus("3-5"), [3, 4, 5]);
  assert.deepEqual(parseCpus("0,4,7-8"), [0, 4, 7, 8]);
  for (const bad of ["", "abc", "-1", "5-3", "1,,2", "0x10", "1-", "-2", "9007199254740992", "0-99999999999"]) {
    assert.throws(() => parseCpus(bad), /cpu spec/, bad);
  }
});

const sleeperArgs = ["-e", "setTimeout(() => {}, 10000);"];

function diagnosticDirectory(t) {
  const directory = mkdtempSync(join(tmpdir(), "logos-latency-diagnostic-"));
  t.after(() => rmSync(directory, { recursive: true, force: true }));
  return directory;
}

test("runPerfDiagnostic returns ETIMEDOUT with null status instead of throwing on timeout", (t) => {
  const directory = diagnosticDirectory(t);
  const log = join(directory, "diagnostic-timeout");
  const timeout = 250;
  const result = runPerfDiagnostic(process.execPath, sleeperArgs, { env: {}, cwd: directory, log, timeout });
  assert.equal(result.status, null);
  assert.equal(result.errorCode, "ETIMEDOUT");
  assert.equal(JSON.parse(readFileSync(log + ".json", "utf8")).status, null);
});

test("runPerfDiagnostic returns a nonzero diagnostic exit status without throwing", (t) => {
  const directory = diagnosticDirectory(t);
  const log = join(directory, "diagnostic-nonzero");
  const timeout = 5000;
  const result = runPerfDiagnostic(process.execPath, ["-e", "process.exit(3);"], { env: {}, cwd: directory, log, timeout });
  assert.equal(result.status, 3);
  assert.equal(result.errorCode, null);
});

test("run() still throws ETIMEDOUT on timeout for ordinary commands", (t) => {
  const directory = diagnosticDirectory(t);
  const log = join(directory, "ordinary-timeout");
  const timeout = 250;
  assert.throws(
    () => run(process.execPath, sleeperArgs, { env: {}, cwd: directory, log, timeout }),
    (error) => error.code === "ETIMEDOUT",
  );
});
