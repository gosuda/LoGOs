---
name: prove-pid-collision-retry-in-vivo
description: 'Use when a test creates pid-named directories with an EEXIST retry and the retry branch must be proven in vivo rather than assumed from a green suite.'
---

# Prove a pid-keyed EEXIST retry fires in vivo

A green suite never proves a collision-retry branch: fresh sandboxes and
unique tmpdirs mean the collision never happens. Seeding by predicted
pid fails twice over: the pid space is randomized (a child can land
hundreds of thousands of pids away), and seeding with forked `mkdir`s
burns ~4 pids per seeded name, so the target always lands past the
window. `unshare --pid` is often blocked (EPERM without privileges).

## The working recipe: exec-inheritance

A launcher learns its own pid, seeds the colliding names in-process, then
`exec`s the test binary — the binary inherits the pid, so the collision
is guaranteed:

```ocaml
(* exec_seed.ml — run: TMPDIR=$d ocaml unix.cma exec_seed.ml *)
let () =
  let tmp = Sys.getenv "TMPDIR" in
  let pid = Unix.getpid () in
  List.iter
    (fun n ->
      let dir = Printf.sprintf "%s/<prefix>-%s-%d-0" tmp n pid in
      (try Unix.mkdir dir 0o700
       with Unix.Unix_error (Unix.EEXIST, _, _) -> ()))
    [ "name-a"; "name-b" ];
  Unix.execv "/abs/path/to/test_binary" [| "test_binary"; "test"; "suite" |]
```

```sh
d=$(mktemp -d)
TMPDIR="$d" ocaml unix.cma exec_seed.ml
ls "$d" | grep -- '-1$'   # retry-created dirs prove the branch fired
```

Notes:
- `ocaml` needs `unix.cma` passed explicitly or `Unix` is unbound.
- Proof requires both the green run and the `-1`-suffixed dirs on disk.
  Green alone is inconclusive (the retry may never have fired).
- Report scope honestly: a direct binary run executes only the named
  suite; other tests SKIP outside the dune harness.
- Equivalent trick elsewhere: any language's `exec` after in-process
  seeding; `os.mkdir` in Python burns zero pids the same way.
