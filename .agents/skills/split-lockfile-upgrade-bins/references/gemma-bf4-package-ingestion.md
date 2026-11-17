---
name: gemma-bf4-package-ingestion
description: 'Use when a kwat Gemma-4 bf4 package shows target.layers 0, bench fails with q_proj.weight or model.safetensors, or open_package rejects undeclared tensor_cache files. Fixes publisher, state dict bypass, and verification allowlist, then republishes. Not for wheel A/B runs: use skill://rebuild-reverted-optimization/references/tt-metal-wheel-kernel-ab.md'
---

# Fix Gemma-4 bf4 package ingestion

A Gemma-4 bf4 package on Blackhole p100a can lose its text tower (`target.layers.*` missing) or fail `kwat.bench --model <package>` with `KeyError: 'q_proj.weight'`, `OSError: no model.safetensors`, or `undeclared extra package file: runtime/.../tensor_cache_bf16/...`. Diagnose the MANIFEST first, then fix publisher, loader bypass, and verification, and republish.

## Procedure

1. Diagnose the MANIFEST before touching code.
   ```bash
   cat /media/dev/3A9E-7104/kwat/packages/Gemma-E2B/MANIFEST.json | python3 -c "import json; m=json.load(open('/media/dev/3A9E-7104/kwat/packages/Gemma-E2B/MANIFEST.json')); print('target', len([x for x in m['tensors'] if x['name'].startswith('target.')])); print('target.layers', len([x for x in m['tensors'] if 'target.layers' in x['name']]));"
   ```
   `target.layers 0` is a publisher bug. HF Gemma-4 multimodal checkpoints nest text under `model.language_model.layers.{i}.*` rather than `model.layers.{i}.*`.
2. Add dual-prefix helpers in `_plan_member_tensors` in `src/kwat/gemma_publisher.py`.
   ```python
   def _dual(suffix: str) -> tuple[str, str]:
       return (f"model.layers.{suffix}", f"model.language_model.layers.{suffix}")
   def _dual3(prefix: str, names: tuple[str,str,str]) -> tuple[str,str,str,str,str,str]:
       a,b,c = names
       return (f"model.layers.{prefix}.{a}", f"model.layers.{prefix}.{b}", f"model.layers.{prefix}.{c}",
               f"model.language_model.layers.{prefix}.{a}", f"model.language_model.layers.{prefix}.{b}", f"model.language_model.layers.{prefix}.{c}")
   ```
3. Change per-layer plans to emit both prefixes, for example `source_keys=_dual(f"{i}.self_attn.o_proj.weight")`, and for `wqkv` use `source_keys=_dual3(f"{i}.self_attn", ("q_proj.weight","k_proj.weight","v_proj.weight"))`.
4. Fix the `fuse_wqkv` transform to try both prefixes. `fuse_wqkv` has fixed indices 0,1,2, so appending extra keys at 3-5 without updating the transform does nothing.
   ```python
   def _get(idx):
       for j in (idx, idx+3):
           if j < len(plan.source_keys):
               found = _find_key(state, plan.source_keys[j])
               if found is not None: return found
       return None
   q_w=_get(0); k_w=_get(1); v_w=_get(2)
   ```
5. Fix the state dict bypass in `src/kwat/patch.py`. Package runtime dirs have no `model.safetensors`.
   When the binding matches `weights_path`, redirect to the HF cache (`packages/<Name>` -> `hf/<Name>`) and call the original `load_state_dict`. Then rewrite `model.language_model.` to `model.` so both prefixes exist.
   The rewrite must add keys, because otherwise the `model.language_model.layers` vs `model.layers` mismatch persists.
   ```python
   result = original(str(hf_dir), dummy_weights=dummy_weights)
   rewritten = {}
   for k,v in result.items():
       rewritten[k]=v
       if k.startswith("model.language_model."):
           alt="model."+k[len("model.language_model."): ]
           if alt not in rewritten: rewritten[alt]=v
   return rewritten
   ```
6. Keep the `load_attention_weights` wrapper that loads fused `wqkv` directly from package tensorbins. Skip `wqkv` in any tensorbin-backed HF dict attempt.
7. Allow derived TTNN cache in `_reject_undeclared_files` in `src/kwat/package.py`. Redirecting the cache outside the package is the alternative, and the allowlist is the minimal fix.
   ```python
   if rel.startswith("runtime/") and "tensor_cache" in rel:
       continue
   ```
8. Verify on CPU with no device in under 30 seconds before any device smoke.
   ```bash
   PYTHONPATH=src uv run python -c "
   from pathlib import Path; from kwat.package import open_package; from kwat.package_loader import PackageTensorLoader; from kwat.patch import bind_gemma_package_loader, install_gemma4_weight_loaders, install, _install_gemma4_state_dict_bypass; from models.demos.gemma4.tt.model_config import Gemma4ModelArgs; from models.demos.gemma4.utils.substate import substate
   pkg=open_package(Path('/media/dev/3A9E-7104/kwat/packages/Gemma-E2B')); loader=PackageTensorLoader(pkg); bind_gemma_package_loader(loader, member='target'); install(); install_gemma4_weight_loaders(); _install_gemma4_state_dict_bypass(); sd=Gemma4ModelArgs.load_state_dict(str(loader.member_runtime_dir('target'))); print(len(sd), 'q_proj' in str([k for k in sd if 'q_proj' in k][:1]), substate(substate(sd,'model.layers.0'),'self_attn').keys())
   "
   ```
9. Run the device smoke serialized, one job at a time. Clear stale caches, then bench.
   ```bash
   pkill -9 -f kwat.bench; tt-smi -r; sleep 5
   rm -rf /media/dev/3A9E-7104/kwat/packages/Gemma-E2B/runtime/target/tensor_cache_bf16
   rm -rf /media/dev/3A9E-7104/kwat/packages/Gemma-E2B/runtime/assistant/tensor_cache_bf16
   timeout 600 bash -c 'PYTHONPATH=src uv run python -m kwat.bench --model /media/dev/3A9E-7104/kwat/packages/Gemma-E2B --driver gemma4-spec --context 512 --max-new-tokens 8 --runs 1 --no-fused-trace --prompt-file prompts/fixed.txt --out /tmp/gemma-e2b-verify.json --trace-region-size 256000000 2>&1 | tail -n 50'
   cat /tmp/gemma-e2b-verify.json | python3 -c "import json; d=json.load(open('/tmp/gemma-e2b-verify.json')); print(d['status'], d.get('error',{}).get('message','')[:500])"
   ```
   The pkill and `tt-smi -r` pair applies only to a wedged bench job launched from this skill's own run. Never kill a foreign session's device work.
10. Republish with empty staging, then verify again.
   ```bash
   rm -rf /media/dev/3A9E-7104/kwat/staging/Gemma-E2B  # staging must be empty
   rm -rf /media/dev/3A9E-7104/kwat/packages/Gemma-E2B
   PYTHONPATH=src uv run python -m kwat.store publish --target Gemma-E2B 2>&1 | tail -n 20
   # Verify again: target.layers should be ~450
   ```

## Traps

- `PYTHONPATH=src uv run python -c "import ast; ast.parse(open('src/kwat/gemma_publisher.py').read())"` after every edit. Incremental PUT edits leave duplicate trailing blocks.
- `dry-run` passes even when the device fails. Full smoke must reach cache generation for all layers.

## Verify

The CPU check prints a nonzero tensor count containing `q_proj` with the expected substate keys. The device smoke reaches cache generation for all layers with `target.layers` near 450 in the republished MANIFEST.
