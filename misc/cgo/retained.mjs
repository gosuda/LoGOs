// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

import assert from "node:assert/strict";
import { execFile } from "node:child_process";
import { createHash } from "node:crypto";
import { readFile, readdir, writeFile } from "node:fs/promises";
import { join, resolve } from "node:path";
import { promisify } from "node:util";
import { experiments } from "./common.mjs";

const execFileAsync = promisify(execFile);
// Pin each archive to its source and exact failed rows before extracting it.
const campaigns = [
  {
    run: 52169509514, artifact: 18002155770,
    revision: "8a2c6dbb79292eddd66595e32476bfddd2d26b92",
    archiveSha256: "e144f950667cc56d922759d45c69ad32fa476994eec15e2f9bc69ad079046177",
    rejected: ["BenchmarkCgoOptNocallback", "BenchmarkCgoOptLateContract", "BenchmarkCgoOptSpanLookup"],
  },
  {
    run: 52400599100, artifact: 18096437079,
    revision: "c0f3f94d44601e89c860ac1d814b4246c1e83675",
    archiveSha256: "eea3567f45a6689de60bc7f7f447d55c1afc8fe13a2259ec1af49d642d70ce77",
    rejected: ["BenchmarkCgoOptNocallback", "BenchmarkCgoOptLateContract"],
  },
  {
    run: 52408292820, artifact: 18099504021,
    revision: "df690b077e797782666745c7d4926041a2254ced",
    archiveSha256: "37cb7a24dac18f6b8d21f66ccc83a705a9dadf9b8c671f74b1228f092c2a72ea",
    rejected: ["BenchmarkCgoOptSpanLookup"],
  },
  {
    run: 52621862629, artifact: 18190726089,
    revision: "787d068e01b5ca80ab9981b66f95565f60d93f19",
    archiveSha256: "4b752623cf8f49b3c25e6ceb96910be23aa044bd486720f175a0b8819770cd89",
    rejected: ["BenchmarkCgoOptNocallback", "BenchmarkCgoOptLateContract",
      "BenchmarkCgoOptSpanLookup", "BenchmarkCgoOptPointerFreeAddress"],
  },
  {
    run: 52622738363, artifact: 18190805555,
    revision: "01c7de7e2b45402f68f8bd8ea8c4dbcdb4a04771",
    archiveSha256: "00605ce547d07f4e961ea3efdbcc2ca39aee6c63f327b3733316ac9d972b2835",
    rejected: ["BenchmarkCgoOptNocallback"],
  },
];

export function retainedCampaign(sha256) {
  const campaign = campaigns.find((entry) => entry.archiveSha256 === sha256);
  assert.ok(campaign, "archive SHA-256 does not match a trusted digest");
  return campaign;
}

const phases = { baseline: experiments.off, candidate: experiments.on, integration: experiments.on };

function digest(data) {
  return createHash("sha256").update(data).digest("hex");
}

async function stageArchive(archive, directory) {
  const data = await readFile(archive);
  const campaign = retainedCampaign(digest(data));
  assert.equal((await readdir(directory)).length, 0, "scratch directory is not empty");
  await writeFile(join(directory, "archive.zip"), data, { flag: "wx", mode: 0o400 });
  return campaign;
}

async function member(directory, name) {
  const { stdout } = await execFileAsync("/usr/bin/unzip", ["-p", "archive.zip", "benchmark/" + name], {
    cwd: directory,
    env: { LC_ALL: "C" },
    encoding: "buffer",
    timeout: 30000,
    maxBuffer: 64 * 1024 * 1024,
  });
  return stdout;
}

async function rejectedRows(directory, expected) {
  const summary = JSON.parse((await member(directory, "summary.json")).toString("utf8"));
  assert.equal(summary.status, "not-accepted");
  const rows = [];
  for (const { name, status, iterations, role } of summary.rows) {
    if (status !== "reference-rejected" && status !== "latency-rejected") continue;
    assert.equal(role, status === "reference-rejected" ? "reference" : "target");
    assert.ok(Number.isSafeInteger(iterations) && iterations > 0, name + ": invalid work");
    const frozen = JSON.parse((await member(directory, name + "/frozen-work.json")).toString("utf8"));
    assert.equal(frozen.name, name);
    assert.equal(frozen.role, role);
    assert.equal(frozen.iterations, iterations);
    rows.push({ name, iterations });
  }
  assert.deepEqual(rows.map((row) => row.name), expected, "unexpected rejected rows");
  return rows;
}

export async function loadCampaign(archive, directory) {
  const scratch = resolve(directory);
  const campaign = await stageArchive(archive, scratch);
  const { fingerprint, builds: manifest } = JSON.parse((await member(scratch, "builds.json")).toString("utf8"));
  assert.equal(fingerprint.head, campaign.revision);
  assert.equal(manifest.candidate.sha256, manifest.integration.sha256);
  assert.notEqual(manifest.baseline.sha256, manifest.candidate.sha256);
  const rows = await rejectedRows(scratch, campaign.rejected);
  const builds = {};
  for (const [phase, experiment] of Object.entries(phases)) {
    const { env, bytes, sha256 } = manifest[phase];
    assert.equal(env.GOEXPERIMENT, experiment, phase + ": unexpected GOEXPERIMENT");
    assert.equal(env.GOMAXPROCS, "1");
    assert.equal(env.GOFLAGS, "-p=1");
    const data = await member(scratch, phase + "/testlogos.test");
    assert.equal(data.length, bytes, phase + ": executable size differs from builds.json");
    assert.equal(digest(data), sha256, phase + ": executable SHA-256 differs from builds.json");
    const binary = join(scratch, phase + ".test");
    await writeFile(binary, data, { flag: "wx", mode: 0o500 });
    builds[phase] = { binary, sha256, experiment };
  }
  return { ...campaign, builds, rows };
}
