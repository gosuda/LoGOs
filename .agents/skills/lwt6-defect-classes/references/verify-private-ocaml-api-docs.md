---
name: verify-private-ocaml-api-docs
description: 'Use when Dune @doc passes without rendering a private OCaml library, variant docs attach to constructors, or Stdlib exception references remain unresolved despite correct source.'
---

# Verify private OCaml API documentation

A successful `@doc` build does not prove that a private library's interface documentation was checked. Verify the generated surface, not just the exit code.

## Establish the documentation scope

1. Read the library stanza. A library without `public_name` is private.
2. Run the appropriate alias from the intended checkout, with an explicit root:
   - Public package documentation: `opam exec --switch=<switch> -- dune build --root . @doc`
   - Private library APIs: `opam exec --switch=<switch> -- dune build --root . @doc-private`
3. Locate the actual module HTML. A package index alone is not API documentation. Private pages can live under `_build/default/_doc/_html/<library>@<hash>/<wrapper>/<module>/index.html`; discover the path rather than hard-coding the hash.
4. Inspect warnings even when the command exits zero. Odoc warnings can be nonfatal.

In a nested reconstruction checkout, every Dune command needs the intended working directory and `--root .`. Otherwise Dune can operate on the parent project.

## Check variant documentation attachment

A type description immediately after the final variant constructor can attach to that constructor. Moving it onto the following line does not necessarily fix the attachment.

Prefer an unambiguous placement before the variant declaration, separated from the preceding declaration:

```ocaml
(** The type for approval modes. *)
type mode =
  | Prompt
  | Auto_edit
  | Yolo
```

Inspect the generated HTML. A description inside an element such as `type-mode.Yolo` documents the constructor, not the type. Do not move correctly attached descriptions below variants merely to make source placement uniform.

## Check bracketed code markup

Quotes inside odoc's inline code markup do not protect unmatched brackets. This form warns:

```ocaml
(** [reset] is the SGR reset sequence ["\027[0m"]. *)
```

Escape the bracket for odoc:

```ocaml
(** [reset] is the SGR reset sequence ["\027\[0m"]. *)
```

The escaped form was verified with `Odoc_parser.parse_comment` and `Odoc_parser.warnings` from odoc-parser 3.2.1. Check the current parser signature before writing a probe. Preserve the actual runtime string; this is a documentation-only escape.

## Separate external-link limitations from source errors

Verified with Dune 3.24.2 and odoc 3.2.1:

- The legacy `@doc` and `@doc-private` rules omit external documentation units from their link environment. An accurate `@raise Invalid_argument` can therefore warn that the reference is unresolved.
- Qualifying it as `Stdlib.Invalid_argument` or adding `(libraries stdlib)` alone did not resolve the link in a fresh isolated fixture.
- A quiet incremental build after a configuration change was misleading. The generated HTML still contained unlinked text, and a fresh fixture reproduced the warning.

Do not add public aliases, re-export Stdlib, change library visibility, suppress warnings, or remove an exception guarantee just to satisfy the legacy driver.

For a project with a declared package, the same stable Dune release ships an experimental alternative:

```sh
opam exec --switch=<switch> -- dune build --root . @doc-new
```

Its output is under `_build/default/_doc_new/html/docs/`. In the verified project, the unchanged exception tag linked to `stdlib/Stdlib/index.html#exception-Invalid_argument`, and the target file existed. Other dependency/index warnings and an external expansion diagnostic still appeared. This proved that link, not an entirely clean documentation build.

Treat `@doc-new` as an explicitly identified experimental diagnostic, not an automatic project-default change. Recheck support on other Dune versions. The package-less relative target `dune build _doc_new/html/docs` failed in the observed environment; do not present it as a verified fallback.

## Evidence required

Record:

- The checkout, tool versions, command, exit status, and warnings.
- Whether real module pages were generated.
- The attachment target or hyperlink inspected, including whether a local target exists.
- The distinction between project markup defects and external-driver limitations.
- Whether the proposed correction was only tested in a disposable fixture or actually applied to project source.

Use fresh isolated fixtures for configuration comparisons when cached silence could hide a failed link. Keep fixtures outside the production source directories. Do not clean or rewrite the user's checkout merely to obtain fresh documentation evidence.

Source references for the verified driver distinction: Dune `src/dune_rules/odoc/odoc.ml`, especially external-library filtering in `odoc_include_flags`, and `src/dune_rules/odoc/odoc_new.ml`, which builds the dependency documentation closure. Official guidance: https://dune.readthedocs.io/en/stable/documentation.html and https://ocaml.github.io/odoc/odoc/odoc_for_authors.html .
