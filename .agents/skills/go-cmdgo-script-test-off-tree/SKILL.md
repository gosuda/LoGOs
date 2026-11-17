---
name: go-cmdgo-script-test-off-tree
description: Use when a cmd/go TestScript txtar or its Go code must be proven red and green while the built Go tree is busy or must stay unedited.
---

# Run a cmd/go script test off the built tree

Use this when a fix lives in a second checkout (edit checkout `N`) and the built toolchain tree (`W`) runs a long suite or must not be edited. `go test -overlay` replaces Go files, but `TestScript` reads `testdata/script/*.txt` from the working directory, so an overlay never reaches a changed script.

## Procedure

1. Write the overlay: `{"Replace":{"W/src/<pkg>/<file>.go":"N/src/<pkg>/<file>.go", ...}}`. List every Go file of the package that differs between `W` and `N`, tests included. For the red side, point the implementation files at copies made with `git -C N show HEAD:<path>`.
2. Build the test binaries from `W/src` with the toolchain of `W`:
   - green: `go test -c -overlay green.json -o go-green.test cmd/go`
   - red: `go test -c -o go-red.test cmd/go` (or with the red overlay)
   The cmd/go test binary acts as the `go` command inside scripts, so the overlay code runs in the script.
3. Make a scratch working directory: `mkdir scratch && cp -rs W/src/cmd/go/testdata scratch/testdata` (symlink copy), then replace the one script with a real copy of the changed file: `rm scratch/testdata/script/<name>.txt && cp N/.../<name>.txt scratch/testdata/script/`.
4. Run each binary with the scratch directory as working directory: `<bin> -test.count=1 -test.run 'TestScript/^<name>$'`. Expect the red binary to fail at the new script line and the green one to print `PASS`.

## Limits

- A script that compiles packages from GOROOT source (for example `logos/rt` or `runtime`) still reads `W`'s source. Prove those changes with a direct build in a scratch module: `GOOS=... go build -overlay <json> -o out .`, then run the artifact.
- Embedded files: copy the changed asset over the emitted file in the scratch module when the installed command embeds the old one.
- A new file needs an overlay entry whose left side is the path it would have in `W`.

## Traps

- Read a command's exit status from a redirect to a file, never after `| tail`: the pipeline reports the last command, and a failing linter or test then looks green.
- Keep `TMPDIR` off `/tmp` when `/tmp` has no free inodes; helper scripts that call `mktemp` fail with "No space left on device" although bytes are free.
- Do not run plain `go vet` on standard packages against a shared `GOCACHE` while a full matrix runs: it makes `cmd/go` `TestScript/vet_flags` fail in that matrix.
