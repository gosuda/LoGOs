// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

import { appendFileSync, mkdirSync, readFileSync, realpathSync, statSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { benchmarkRows } from "./check.mjs";
import { root, go, experiments, goEnv, run, saveJSON, sha256, snapshot, toolPath } from "./common.mjs";

export const benchmarkName = "BenchmarkCgoOptNocallback";
export const packagePath = "cmd/cgo/internal/testlogos";
const noiseLimit = 0.20;
const phases = ["baseline", "candidate"];

function insist(condition, message) {
  if (!condition) throw new Error(message);
}

function positive(value) {
  insist(Number.isFinite(value) && value > 0, "sample must be finite and positive");
  return value;
}

function middle(sorted) {
  const i = Math.floor(sorted.length / 2);
  return sorted.length % 2 === 0 ? (sorted[i - 1] + sorted[i]) / 2 : sorted[i];
}

export function median(values) {
  return middle([...values].sort((a, b) => a - b));
}

function moments(values) {
  const mean = values.reduce((sum, value) => sum + value, 0) / values.length;
  const variance = values.length > 1
    ? values.reduce((sum, value) => sum + (value - mean) ** 2, 0) / (values.length - 1) : 0;
  return { mean, standardDeviation: Math.sqrt(variance) };
}

export function summarize(values) {
  insist(Array.isArray(values) && values.length > 0, "no samples to summarize");
  for (const value of values) positive(value);
  const sorted = [...values].sort((a, b) => a - b);
  const medianValue = middle(sorted);
  const { mean, standardDeviation } = moments(values);
  const mad = median(values.map((value) => Math.abs(value - medianValue)));
  const threshold = 6 * 1.4826 * (mad || medianValue * 0.05);
  const outliers = values.map((value, index) => ({ index, value }))
    .filter(({ value }) => Math.abs(value - medianValue) > threshold);
  return { samples: values.length, median: medianValue, mean, standardDeviation,
    minimum: sorted[0], maximum: sorted.at(-1), noise: standardDeviation / medianValue,
    outliers };
}

export function tCritical95(df) {
  const table = [
    12.706, 4.303, 3.182, 2.776, 2.571, 2.447, 2.365, 2.306, 2.262, 2.228,
    2.201, 2.179, 2.160, 2.145, 2.131, 2.120, 2.110, 2.101, 2.093, 2.086,
    2.080, 2.074, 2.069, 2.064, 2.060, 2.056, 2.052, 2.048, 2.045, 2.042,
  ];
  insist(Number.isSafeInteger(df) && df > 0, "invalid degrees of freedom");
  return table[Math.min(df, table.length) - 1];
}

export function paired(baselineSamples, candidateSamples) {
  const ordered = (samples) => [...samples].sort((a, b) => a.index - b.index);
  const baseline = ordered(baselineSamples);
  const candidate = ordered(candidateSamples);
  insist(baseline.length === candidate.length && baseline.length > 0,
    "paired samples require equal nonzero counts");
  const differences = baseline.map((sample, i) => {
    const { index } = sample;
    insist(Number.isSafeInteger(index) && index >= 0 && index === candidate[i].index &&
      index !== baseline[i - 1]?.index, "duplicate or unmatched pair index");
    const off = positive(sample.nanoseconds);
    const on = positive(candidate[i].nanoseconds);
    return { index, baseline: off, candidate: on, value: off - on };
  });
  const values = differences.map((row) => row.value);
  const n = values.length;
  const { mean, standardDeviation } = moments(values);
  const margin = n > 1 ? tCritical95(n - 1) * standardDeviation / Math.sqrt(n) : null;
  return { pairs: n, differences, medianDifference: median(values), meanDifference: mean,
    standardDeviation, signs: {
      positive: values.filter((value) => value > 0).length,
      negative: values.filter((value) => value < 0).length,
      zero: values.filter((value) => value === 0).length,
    },
    confidenceInterval95: margin === null ? null : [mean - margin, mean + margin] };
}

export function classify(summary, diff) {
  if (diff.pairs < 2 || phases.some((phase) => summary[phase].samples !== diff.pairs)) {
    return { status: "blocked", detail: "need at least two complete pairs with matching counts" };
  }
  const blocked = phases.filter((phase) => summary[phase].noise > noiseLimit);
  if (blocked.length > 0) {
    return { status: "noise-blocked", noiseBlocked: blocked,
      detail: "inconclusive: sample SD exceeds 20% of the median" };
  }
  const spread = Math.max(summary.baseline.standardDeviation, summary.candidate.standardDeviation);
  const { signs, confidenceInterval95: [low, high], medianDifference } = diff;
  const candidateFaster = signs.positive === diff.pairs && medianDifference > spread && low > spread;
  const baselineFaster = signs.negative === diff.pairs && medianDifference < -spread && high < -spread;
  if (candidateFaster || baselineFaster) {
    return { status: candidateFaster ? "conclusive-candidate-faster" : "conclusive-baseline-faster",
      medianDifference, spread, detail: "all pairs agree and the interval clears both sample SDs" };
  }
  return { status: "inconclusive-difference-within-noise", medianDifference, spread,
    detail: "pairs disagree or the on/off difference does not clear run-to-run variation" };
}

export function parseBenchLine(line, iterations) {
  insist(!/^\s*BenchmarkCgoOptNocallback-\d+\s/m.test(line), "expected GOMAXPROCS=1");
  const [row] = benchmarkRows(line, benchmarkName, iterations, 1);
  return { name: benchmarkName, ...row };
}

export function parseCpus(spec) {
  insist(typeof spec === "string" && spec.length > 0, "cpu spec must be a nonempty string");
  const cpus = new Set();
  for (const part of spec.split(",")) {
    const match = /^(\d+)(?:-(\d+))?$/.exec(part);
    insist(match !== null, "invalid cpu spec: " + spec);
    const first = Number(match[1]);
    const last = match[2] === undefined ? first : Number(match[2]);
    insist(Number.isSafeInteger(last) && last >= first && last - first < 1048576,
      "invalid cpu spec: " + spec);
    for (let cpu = first; cpu <= last; cpu++) cpus.add(cpu);
  }
  return [...cpus];
}

function benchArgs(iterations) {
  const benchtime = typeof iterations === "string" ? iterations : iterations + "x";
  return ["-test.run=^$", "-test.bench=^" + benchmarkName + "$",
    "-test.benchtime=" + benchtime, "-test.benchmem"];
}

export function runPerfDiagnostic(command, args, options) {
  try {
    const result = run(command, args, { ...options, allowFailure: true });
    return { status: result.status, errorCode: null };
  } catch (error) {
    if (error?.code === "ETIMEDOUT") return { status: null, errorCode: "ETIMEDOUT" };
    throw error;
  }
}

function optionalText(path) {
  try {
    return readFileSync(path, "utf8").trim();
  } catch (error) {
    if (error.code === "ENOENT" || error.code === "EACCES" || error.code === "EPERM") return null;
    throw error;
  }
}

function cpuSample(cpu) {
  const base = "/sys/devices/system/cpu/cpu" + cpu;
  const frequency = optionalText(join(base, "cpufreq/scaling_cur_freq"));
  return { frequencyKHz: frequency === null ? null : Number(frequency),
    governor: optionalText(join(base, "cpufreq/scaling_governor")),
    coreThrottleCount: optionalText(join(base, "thermal_throttle/core_throttle_count")),
    cgroupRootCpuStat: optionalText("/sys/fs/cgroup/cpu.stat"),
    loadavg: optionalText("/proc/loadavg") };
}

function parseArgs(argv) {
  const options = { cpu: null, pairs: 10, warmups: 3, directory: null, smoke: false };
  const usage = "usage: node latency.mjs (--cpu N | --smoke) [--pairs N] [--warmups N] EVIDENCE_DIRECTORY";
  for (let i = 0; i < argv.length; i++) {
    const raw = argv[i];
    if (raw === "--smoke") {
      options.smoke = true;
    } else if (raw.startsWith("--")) {
      const match = /^--(cpu|pairs|warmups)(?:=(.*))?$/.exec(raw);
      insist(match, usage);
      const value = match[2] ?? argv[++i];
      insist(/^\d+$/.test(value) && Number.isSafeInteger(Number(value)), usage);
      options[match[1]] = Number(value);
    } else {
      insist(options.directory === null, usage);
      options.directory = raw;
    }
  }
  insist(options.directory && (options.smoke || options.cpu !== null), usage);
  insist(options.pairs >= 10 && options.warmups >= 3, "need at least 10 pairs and 3 warmups per build");
  return options;
}

function main() {
  const options = parseArgs(process.argv.slice(2));
  const allowed = /^Cpus_allowed_list:\s*(.+)$/m.exec(readFileSync("/proc/self/status", "utf8"));
  const cpus = parseCpus(allowed?.[1]);
  const cpu = options.cpu ?? cpus[0];
  insist(cpus.includes(cpu), "selected CPU is not in the allowed affinity mask");
  const taskset = toolPath("TASKSET");
  const directory = resolve(options.directory);
  insist(directory !== root && !directory.startsWith(root + "/"), "use an evidence directory outside the checkout");
  mkdirSync(dirname(directory), { recursive: true });
  mkdirSync(directory);
  const fingerprint = options.smoke ? null : snapshot(join(directory, "environment"));
  const siblings = optionalText("/sys/devices/system/cpu/cpu" + cpu + "/topology/thread_siblings_list");
  const builds = {};
  const environments = {};
  for (const phase of phases) {
    const experiment = phase === "baseline" ? experiments.off : experiments.on;
    const env = goEnv(experiment, { GOMAXPROCS: "1", GOFLAGS: "-p=1" });
    environments[phase] = env;
    const output = join(directory, phase);
    mkdirSync(output);
    const binary = join(output, "testlogos.test");
    run(go, ["test", "-p=1", "-c", "-o", binary, packagePath],
      { env, cwd: join(root, "src"), log: join(output, "build"), timeout: options.smoke ? 60000 : 1800000 });
    const listed = run(binary, ["-test.list=^" + benchmarkName + "$"],
      { env, log: join(output, "list"), timeout: 5000 }).stdout.trim().split(/\r?\n/);
    insist(listed.filter((name) => name === benchmarkName).length === 1,
      phase + ": expected exactly one " + benchmarkName);
    builds[phase] = { binary, experiment, sha256: sha256(binary), bytes: statSync(binary).size };
  }
  const inputs = { benchmark: benchmarkName, package: packagePath, gomaxprocs: 1, cpu, siblings,
    allowedCpus: allowed[1], builds, fingerprint, smoke: options.smoke };
  saveJSON(join(directory, "builds.json"), inputs);

  const args = (phase, count) => ["-c", String(cpu), builds[phase].binary, ...benchArgs(count)];
  function measure(phase, count, label) {
    const result = run(taskset, args(phase, count), { env: environments[phase],
      log: join(directory, phase, label), timeout: options.smoke ? 10000 : 60000 });
    return parseBenchLine(result.stdout, typeof count === "number" ? count : null);
  }
  if (options.smoke) {
    for (const phase of phases) measure(phase, 1000, "smoke");
    process.stdout.write("Both fixed-count benchmark rows parsed. Smoke only; no latency verdict.\n");
    return;
  }

  let iterations = Math.max(...phases.map((phase) => measure(phase, "2s", "adaptive-pilot").iterations));
  for (let round = 0; ; round++) {
    insist(round < 4, "calibration failed to reach one second on both builds");
    const seconds = phases.map((phase) => measure(phase, iterations, "fixed-pilot-" + round).usefulSeconds);
    const minimum = Math.min(...seconds);
    if (minimum >= 1) break;
    iterations = Math.ceil(iterations * 2 / minimum);
    insist(Number.isSafeInteger(iterations) && iterations > 0, "invalid calibration count");
  }
  const frozen = { benchmark: benchmarkName, iterations, pairs: options.pairs,
    warmups: options.warmups, cpu, unit: "ns/op", difference: "baseline - candidate", noiseLimit };
  saveJSON(join(directory, "frozen-work.json"), frozen);
  const samples = { baseline: [], candidate: [] };
  function runPair(kind, index) {
    const order = index % 2 === 0 ? phases : ["candidate", "baseline"];
    for (const phase of order) {
      const label = kind + "-" + index;
      const before = cpuSample(cpu);
      const row = measure(phase, iterations, label);
      const sample = { kind, index, phase, first: phase === order[0], ...row,
        before, after: cpuSample(cpu), log: join(directory, phase, label) };
      appendFileSync(join(directory, "runs.jsonl"), JSON.stringify(sample) + "\n");
      if (kind === "timed") samples[phase].push(sample);
    }
  }
  for (let i = 0; i < options.warmups; i++) runPair("warmup", i);
  for (let i = 0; i < options.pairs; i++) runPair("timed", i);

  const summaries = Object.fromEntries(phases.map((phase) =>
    [phase, summarize(samples[phase].map((sample) => sample.nanoseconds))]));
  const difference = paired(samples.baseline, samples.candidate);
  const short = phases.filter((phase) => samples[phase].some((sample) => sample.usefulSeconds < 1));
  const verdict = short.length > 0
    ? { status: "blocked", short, detail: "less than one second of useful work; start a new campaign" }
    : classify(summaries, difference);
  if (phases.some((phase) => summaries[phase].noise > noiseLimit)) {
    for (const phase of phases) {
      const log = join(directory, phase, "diagnostic");
      const before = cpuSample(cpu);
      const result = runPerfDiagnostic(taskset, ["-c", String(cpu), "perf", "stat", "-e",
        "task-clock,cpu-migrations,context-switches,cycles", "--", builds[phase].binary,
        ...benchArgs(iterations)], { env: environments[phase], log, timeout: 60000 });
      saveJSON(log + "-cpu.json", { before, after: cpuSample(cpu), status: result.status, errorCode: result.errorCode });
      if (result.status !== 0) console.error("CPU diagnostics unavailable; see " + log + ".stderr");
    }
  }
  for (const phase of phases) {
    insist(sha256(builds[phase].binary) === builds[phase].sha256, phase + " binary changed during the campaign");
  }
  const final = run("git", ["status", "--porcelain"], { env: environments.baseline,
    log: join(directory, "final-status") });
  insist(!final.stdout.trim(), "source checkout changed during the campaign");
  const revision = run("git", ["rev-parse", "HEAD"], { env: environments.baseline,
    log: join(directory, "final-revision") }).stdout.trim();
  insist(revision === fingerprint.head, "source revision changed during the campaign");
  const summary = { ...frozen, status: verdict.status, siblings, builds,
    fingerprint: { head: fingerprint.head, sourceIndexSHA256: fingerprint.sourceIndexSHA256 },
    samples: summaries, paired: difference, verdict,
    floor: "unresolved: neither a C-only call nor a different ABI preserves the ordinary cgo transition, " +
      "callback restriction, result frame, pointer handling, scheduler and GC contract" };
  saveJSON(join(directory, "summary.json"), summary);
  process.stdout.write("CGO_LATENCY " + JSON.stringify(summary) + "\n");
}

const invoked = process.argv[1] && realpathSync(process.argv[1]) === fileURLToPath(import.meta.url);
if (invoked) {
  try {
    main();
  } catch (error) {
    console.error(error.stack || error.message);
    process.exitCode = 1;
  }
}
