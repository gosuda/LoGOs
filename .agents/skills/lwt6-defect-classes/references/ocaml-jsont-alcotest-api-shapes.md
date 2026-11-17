---
name: ocaml-jsont-alcotest-api-shapes
description: 'Use when writing OCaml that touches jsont JSON nodes, alcotest custom testables, or fmt formatting in a strict-warnings dune workspace, or when Jsont/Alcotest API shapes fail to compile.'
---

Use when writing OCaml against jsont, alcotest, or fmt in a dune workspace with warnings-as-errors. These are exact working shapes proven by green builds; each one cost multiple compile iterations when guessed.

## Jsont (bytesrw encoding of `Jsont.json`)

- Decode: `Jsont_bytesrw.decode_string Jsont.json s` returns `(json, string) result`: the error is already a string.
- Encode: `Jsont_bytesrw.encode_string ~format:Jsont.Minify Jsont.json json` returns `(string, string) result`: unwrap it; do not assume string.
- `type json = value node` where `'a node = 'a * Meta.t`: constructors take the tuple: `Jsont.Object (members, _)`, `Jsont.String (value, meta)`, `Jsont.Array (items, _)`, `Jsont.Bool (value, _)`.
- `Jsont.Object`/`Jsont.String` work unqualified (constructors and modules are separate namespaces).
- `type mem = name * json` and `Jsont.Json.find_mem : string -> object' -> mem option`: the return is the PAIR, so destructure `Some (_, value)`, never `Some value` or `Some (Jsont.String _)` directly.
- Builders: `Jsont.Json.{string, int, bool, null (), list, object'}` and `Jsont.Json.mem (Jsont.Json.name n) v`. `Jsont.Json.null` is a function: call it.
- Member lookup helper shape: match `Jsont.Object (members, _) -> Jsont.Json.find_mem name members | _ -> None`, returning `json option` via `Some (_, value)`.

## OCaml pattern/type rules that bite

- Inline record fields of a qualified constructor are UNQUALIFIED in patterns: `Message.Tool_result { call = id; text }`, while `Message.call = id` fails with "Unbound record field". Same for nested records like `Message.Chat { reasoning_content = Some v }`.
- Wrapping a record in a `ref` does NOT make its fields mutable: use functional update (`List.map` over the list) instead of field assignment.
- A record literal `{ prepare; send; ... }` resolves against the most recent record type in scope; annotate `({...} : t)` or it reports "Unbound record field" for fields of the intended type.
- `Fun.const` produces an UNLABELED function: for a field typed `model:string -> _` write `fun ~model:_ -> ...`.
- UTF-8 non-ASCII literals are illegal as `char` (`'·'` is two bytes): split on a string or expose the segments as data.
- `String.split_on_string` does NOT exist in stdlib: split on a char, restructure the producer to expose segments, or scan with `String.index_from_opt`.

## Alcotest

- `Alcotest.of_f` does not exist in current releases. Custom testable: `let module M = struct type t = ... let pp = ... let equal = ... end in (module M : Alcotest.TESTABLE with type t = ...)`.
- Failed checks raise immediately; a "clean" run needs EXIT 0, not absence of FAIL banners.
- A test reusing a `rendered` list captured before later key presses asserts stale state: re-render before every expect after an action.

## fmt

- `Fmt.strf` is deprecated under warnings-as-errors: use `Fmt.str`.

## Procedure when a fixture suite fails on a hand-written parser

1. Fix the parser only when the fixture matches the real wire (e.g. chat first tool_calls chunk carries id + name + empty arguments together; `[DONE]` arrives without the `data:` prefix because the SSE layer already stripped it).
2. When test and implementation disagree, the annex or module doc is the tiebreaker: fix the wrong side, never both to meet in the middle.
3. After any parser fix, re-run the full suite before landing; probe one load-bearing branch with a definition-neutering mutation (unused params trigger warning-as-error, so neuter the body and prefix each param with `_`).
