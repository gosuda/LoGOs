---
name: ocaml-sql-string-continuation
description: 'Use when Caqti/PostgreSQL SQL embedded in OCaml string literals fails with syntax errors at unexpected tokens (near IN, WHERE, AND) or parameter reference parse failures'
---

# OCaml SQL string continuation and Caqti parameter debugging

When embedded SQL in OCaml fails with PostgreSQL `syntax error at or near` on a keyword that is clearly valid, two causes account for nearly all cases in Caqti-based projects.

## Cause 1: Missing space before trailing `\` in string literals

OCaml's `\` at end of line consumes the newline AND the next line's leading whitespace. `"FROM table\"` followed by `"WHERE ..."` joins to the single token `tableWHERE`.

Detect it with `awk '/\\$/ && !/ \\$/ {print FILENAME":"FNR": "$0}' **/*.ml`: any hit inside a string literal is a bug.

Fix: put a space before every trailing `\`:
```ocaml
"SELECT id FROM ergoml_jobs \
 WHERE state IN ('available') AND run_at <= now() \
 LIMIT ?::int FOR UPDATE SKIP LOCKED) \
 UPDATE ergoml_jobs ..."
```

## Cause 2: Bare `?` parameter followed by identifier

Caqti's string-query template parser treats `?` as a parameter reference. A bare `?` followed by whitespace and a letter (`? AND`, `? ORDER`) produces `'A' is not allowed after parameter reference '?'`. 

Fix: cast every parameter with explicit `::type`:
```
WHERE id=?::uuid AND lease_owner=?::text AND lease_token=?::bigint
LIMIT ?::int
now() + (?::float * interval '1 second')
```

The `?::type` form passes both the Caqti parser and PostgreSQL. A bare `?` at end of string or followed by punctuation (`?,` or `?)`) is fine.

## Systematic sweep

After fixing, sweep the entire repo for both patterns:
1. Unspace continuations: the awk command above
2. Bare `?` followed by letter: `grep -n '?[ \t]*[A-Za-z]' --include='*.ml' | grep -v '::'`

Fix all hits in one pass: the compiler stops at the first error per file, so there are always more beneath.

## Table alias gotcha

PostgreSQL rejects `table_name.column` in UPDATE when no alias was set: `UPDATE ergoml_jobs` cannot use `ergoml_jobs.id` in SET/WHERE if you also aliased. Either consistently use `AS alias` everywhere or never alias. Mixed forms compile in Caqti but fail at runtime.
