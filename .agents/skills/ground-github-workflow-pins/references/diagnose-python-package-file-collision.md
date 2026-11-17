---
name: diagnose-python-package-file-collision
description: 'Use when an installed Python package raises ImportError for a symbol its source clearly defines, or two distributions may ship the same module path. Diagnose via dist-info RECORD files and fix by removing the colliding package.'
---

# Diagnose Python package file collisions

## When to use

An `ImportError`/`AttributeError` says a package lacks a symbol that every released version of that package defines (e.g. `cannot import name '__version__' from 'pkg'`). The installed `pkg/__init__.py` on disk does not match any release: the file came from a different distribution.

## Mechanism

Two distributions can ship the same module path (e.g. `agno` and `agno-infra` both ship `agno/__init__.py`). Installers write the path once per distribution; last writer wins, and install order is not guaranteed stable across installer versions or parallel installs. The same path in two RECORD files also means uninstalling either distribution deletes the shared file, breaking the survivor.

## Procedure

1. Read the installed file: `cat .venv/lib/python*/site-packages/<pkg>/__init__.py`. Compare against the released wheel for the pinned version (download from PyPI, unzip, diff). If they differ, a foreign distribution wrote it.
2. Find the owner: `grep -l "<pkg>/__init__.py" .venv/lib/python*/site-packages/*.dist-info/RECORD`. Every dist-info whose RECORD lists the path is a claimant. An empty file has sha256 `47DEQpj8HBSa-_TImW-5JCeuQeRkm5NMpJWZG3hSuFU`.
3. Trace the claimant's entry point: `grep -n "<foreign-pkg>" uv.lock` (or requirements/pyproject) to find which extra or dependency pulls it, often an unused extra.
4. Check usage before removing: `grep -rn "foreign_pkg\|pkg.submodule" src/ tests/`; if nothing imports it, drop the extra/dependency, re-lock, re-sync.
5. Repair the local venv: uninstalling the foreign package deletes the shared file, so re-sync with `--reinstall-package <pkg>` (uv) to restore the real file.
6. Verify: import the symbol, boot the real entrypoint (e.g. `gunicorn pkg.main:app`), run the suite.

## Gotchas

- A clean boot only proves patches/guards fail closed, not that upstream code is unchanged, so diff the touched upstream files between old and new versions when bumping a pinned package.
- Verify advisor claims of "version missing from PyPI" with `curl -s -o /dev/null -w "%{http_code}" https://pypi.org/pypi/<pkg>/<ver>/json` before acting on them.
- Moving base-image tags (e.g. `uv:python3.13-trixie-slim`) make install order non-reproducible between local and CI/deploy environments: the same lockfile can produce different winners.
