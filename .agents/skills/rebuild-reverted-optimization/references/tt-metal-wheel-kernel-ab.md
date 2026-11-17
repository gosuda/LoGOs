---
name: tt-metal-wheel-kernel-ab
description: 'Use when A/B-testing two ttnn wheel versions or smoke-testing an edited JIT kernel header such as `compute_common.hpp` on Tenstorrent hardware via the `kwat` package bench, with no C++ source build. Set a per-venv `TT_METAL_CACHE` and arbitrate the device before every run.'
---

# A/B ttnn wheels and swap kernel headers without a source build

Two wheel venvs turn version comparison and kernel-header experiments into a one-run loop instead of a build. A stale shared JIT cache or a foreign device holder poisons the run before the kernel code even matters.

## Setup

- Create per-version venvs: `uv venv --python /usr/bin/python3.12 ~/venv-ttnn-XXXX`, then `uv pip install --python ~/venv-ttnn-XXXX/bin/python ttnn==<ver> torch loguru pytest`. Wheels need cp310 or cp312, because host python3.14 has no wheel.
- For `kwat` bench runs, add `uv pip install --python <venv>/bin/python psutil pyyaml requests pytz` to each venv.
- Kernel sources ship inside the wheel at `<site-packages>/ttnn/ttnn/cpp/ttnn/operations/**/kernels/**/*`, with the doubled `ttnn/ttnn/cpp` prefix, and are byte-identical to the repo tag's files. Verify with a diff against `git show <tag>:<path>`.
- Run from a neutral cwd such as `/tmp`, never from the repo checkout.

## Mandatory per-venv JIT cache

- Set a distinct `TT_METAL_CACHE` per venv, for example `TT_METAL_CACHE=~/.cache/ttm-0750`.
- The shared default `~/.cache/tt-metal-cache` collides across source roots. A wheel run can reuse cached kernel dirs pointing at a repo checkout and fail with ncrisc compile errors mixing repo sources against wheel headers.
- Symptom: dispatch-kernel errors like `'COMPLETION_COUNTER_OFFSET' was not declared`.
- The env var is `TT_METAL_CACHE`, not `TT_METAL_CACHE_PATH`.

## Device arbitration

- Run `fuser -v /dev/tenstorrent/0` before every run. A concurrent session holding the device causes SIGBUS, DMA-pin, and sysmem-NOC conflicts.
- When another process holds the device, wait for it to free. Never run `tt-smi -r 0` while it is held, and kill only processes started in this run.

## Procedure

1. Arbitrate the device with `fuser -v /dev/tenstorrent/0` and wait out any foreign session.
2. Export `TT_METAL_HOME=<site-packages>/ttnn`, `TT_METAL_CACHE=<per-venv dir>`, and `PYTHONPATH=<kwat-src>:<tt-metal repo root>` from the neutral cwd. kwat imports `models.demos.blackhole.qwen36.*` from the repo checkout.
3. Run the bench in each venv:
   ```sh
   python -m kwat.bench --model /media/dev/3A9E-7104/kwat/packages/KAT --prompt-file /home/dev/tenstorrent/kwat/prompts/fixed.txt --max-new-tokens 32 --runs 1 --no-fused-trace --context 2048 --chunk-size 512 --kv-dtype bfp8 --page-block-size 64 --out /tmp/result.json
   ```
   A run takes about 4 minutes on a warm cache and 10 cold.
4. Read the verdict from `runs[0].generated_token_ids` across the two runs, token-exact, not `output_text`. A coherent 0.74.0 reference yields `[32, 20340, 8404, 17830, 15089, 318, 24797, ...]`.
5. Mind the bench flags: `--no-fused-trace` runs eager masked-bucket prefill (`bench.py` calls `model.prefill_masked_bucket`, the `#52218` entry point). `--kv-dtype bf16` is unsupported on the package route because of DMA pin failure, so use `bfp8`.

## Header-edit loop

1. Back up the installed header: `cp <venv>/.../sdpa/device/kernels/compute/compute_common.hpp /tmp/backup.hpp`.
2. Edit the header in the venv's site-packages, or copy the edited repo header over it.
3. Clear the venv's JIT cache before each rerun, so a stale compiled kernel cannot mask the edit.
4. Re-run the repro. Each iteration costs one run, not a build.
5. Restore with `cp` and confirm `md5sum` matches the original.
6. State any post-release delta between repo-main headers and the wheel's headers in evidence claims, because repo-main may carry changes the wheel lacks.

## Op-level SDPA and paged repro gotchas

- Chunked SDPA requires page table stick size `% 32 == 0` (factory TT_FATAL). Pad the page table and point pad entries at a known-garbage block so mask leaks read garbage.
- Flexible chunked SDPA (`chunk_start_idx` as device tensor) sets `Sk = Sq + page_table.padded_shape()[1] * block_size`. The kernel walks the full page table including unwritten pages and relies on runtime mask stamping. The legacy host-int path uses `Sk = chunk_start + Sq`.
- Fill unused cache pages with a large sentinel (`1e4`) so a mask leak shows as overflow-class output.
- Op-level passes do not exonerate the full model: plain, chunked-legacy, and chunked-flex paths can all pass while the full model still fails. Escalate to a layer-level repro with the model's exact op sequence, then the real checkpoint.

## Model-level runs from a wheel venv

- Run `uv pip install transformers safetensors pydantic`, because the wheel does not pull them and repo demos import them.
- MoE configs without dense FFN keys (for example KAT-Coder) need `intermediate_size` injected from `moe_intermediate_size` before `ModelArgs._set_params_from_dict`, else `KeyError: 'ffn_dim_multiplier'` (`models/tt_transformers/tt/model_config.py`).
- A trimmed checkpoint loads via HF `from_pretrained`. Cut `config.num_hidden_layers` to 4, and filter the index to the shards holding those layers, the embedding, the final norm, and lm_head. It reproduces early-layer faults without the full download.

## Release commits and fork pushes

- Plain `v0.7x.0` tags are not advertised by `git ls-remote`. Resolve via `gh api repos/tenstorrent/tt-metal/git/refs/tags/v0.75.0 --jq .object.sha`, then `git fetch origin <tag-sha>` and `git rev-parse <sha>^{commit}`.
- Known commits: v0.75.0 `d9a68815f5f`, v0.74.0 `c49bb7625e6`.
- Pushing to a tt-metal fork needs `--no-recurse-submodules`. Otherwise the push fails on `tt_metal/third_party/tracy` with `failed to push all needed submodules`.

## Traps

- `SIGBUS`, DMA-pin, or NOC failures mid-run: another session holds `/dev/tenstorrent/0`. Re-check with `fuser -v /dev/tenstorrent/0`, wait for it to free, and never kill the user's processes.
- Trusting an op-level pass as model-level proof: escalate to the layer-level repro before drawing conclusions.

## Verify

- `fuser -v /dev/tenstorrent/0` reported no foreign holder before every run, and each venv used its own `TT_METAL_CACHE`.
- The two runs' `runs[0].generated_token_ids` were compared token-exact, and `git rev-parse <sha>^{commit}` resolved the release commit.
