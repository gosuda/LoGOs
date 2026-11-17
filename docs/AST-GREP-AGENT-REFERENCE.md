# ast-grep Agent Reference - Comprehensive Guide

> **Purpose**: Single-file reference for LLM code agents working with ast-grep
> **Version**: Based on ast-grep.github.io documentation (fetched 2025-10-01)
> **Format**: Optimized for quick lookup and code generation tasks

---

## Table of Contents

1. [Quick Start & Installation](#quick-start)
2. [Core Concepts](#core-concepts)
3. [Pattern Syntax Reference](#pattern-syntax)
4. [Rule Types](#rule-types)
5. [CLI Commands](#cli-commands)
6. [Language Catalog](#language-catalog)
7. [Common Patterns Library](#common-patterns)
8. [Best Practices](#best-practices)

---

## Quick Start

### Installation

```bash
# Homebrew
brew install ast-grep

# Cargo
cargo install ast-grep --locked

# npm
npm i @ast-grep/cli -g

# pip
pip install ast-grep-cli
```

### Basic Usage

```bash
# Search for pattern
ast-grep run -p 'console.log($MSG)' -l javascript

# Search and replace
ast-grep run -p 'var $VAR = $VAL' -r 'const $VAR = $VAL' -l javascript

# Scan project with rules
ast-grep scan

# Test rules
ast-grep test
```

---

## Core Concepts

### AST-Based Matching
- ast-grep uses Abstract Syntax Trees (AST) via tree-sitter
- Patterns match code structure, not just text
- Must write valid, parseable code as patterns

### Meta-Variables
- **Single node**: `$VAR`, `$NAME`, `$EXPR`
- **Multiple nodes**: `$$$ARGS`, `$$$BODY`
- **Non-capturing**: `$_VAR` (underscore prefix)

### Key Principles
1. Pattern must be valid code
2. Matches structural equivalence
3. Language-specific parsing
4. Context matters for ambiguous patterns

---

## Pattern Syntax

### Meta-Variable Rules

**Valid Names**:
- `$META` - uppercase letters
- `$META_VAR` - with underscores
- `$META_VAR1` - with numbers
- `$_` - anonymous
- `$_123` - anonymous with number

**Invalid Names**:
- `$invalid` - lowercase
- `$Svalue` - mixed case
- `$123` - starts with number
- `$KEBAB-CASE` - contains dash

### Single Meta-Variable

```javascript
// Pattern
console.log($GREETING)

// Matches
console.log('Hello')
console.log('World')
console.log(variable)
```

### Multi Meta-Variable

```javascript
// Pattern
console.log($$$)

// Matches
console.log()
console.log('hello')
console.log('a', 'b', 'c')
console.log(...args)
```

### Capturing Meta-Variables

```javascript
// Pattern: $A == $A
// Matches
a == a
1 + 1 == 1 + 1

// Does NOT match
a == b
```

### Non-Capturing with Underscore

```javascript
// Pattern: $_FUNC($_ARGS)
// Matches any function call
test()
test(1, 2)
test(...args)
```

---

## Rule Types

### 1. Atomic Rules

Match individual AST nodes.

#### pattern

```yaml
rule:
  pattern: console.log($MSG)
```

**Pattern Object** (for ambiguous code):
```yaml
rule:
  pattern:
    context: 'function test() { foo($ARG) }'
    selector: call_expression
```

#### kind

```yaml
rule:
  kind: function_declaration
```

Common kinds by language:
- **JavaScript**: `call_expression`, `function_declaration`, `arrow_function`
- **Python**: `function_definition`, `call`, `import_statement`
- **Rust**: `function_item`, `macro_invocation`, `struct_item`
- **Go**: `function_declaration`, `call_expression`, `import_spec`

#### regex

```yaml
rule:
  regex: ^test.*
  kind: identifier
```

#### nthChild

```yaml
rule:
  nthChild: 2  # Second child node
```

#### range

```yaml
rule:
  range:
    start: {line: 0, column: 0}
    end: {line: 10, column: 0}
```

### 2. Relational Rules

Filter based on node relationships.

#### inside

```yaml
rule:
  pattern: await $PROMISE
  inside:
    kind: for_statement
    stopBy: end
```

**stopBy options**:
- `end` - search to root/leaf
- `neighbor` - direct children only (default)
- Rule object - stop when rule matches

#### has

```yaml
rule:
  kind: function_declaration
  has:
    pattern: console.log($$$)
```

#### follows

```yaml
rule:
  pattern: $VAR
  follows:
    pattern: const $VAR = $$$
```

#### precedes

```yaml
rule:
  pattern: $VAR
  precedes:
    pattern: return $VAR
```

### 3. Composite Rules

Combine multiple rules with logic.

#### all

```yaml
rule:
  all:
    - pattern: console.log($MSG)
    - kind: expression_statement
```

#### any

```yaml
rule:
  any:
    - pattern: var $VAR = $VAL
    - pattern: let $VAR = $VAL
    - pattern: const $VAR = $VAL
```

#### not

```yaml
rule:
  pattern: console.log($$$)
  not:
    inside:
      kind: catch_clause
```

#### matches

```yaml
utils:
  is-test-function:
    kind: function_declaration
    has:
      regex: ^test
rule:
  matches: is-test-function
```

### 4. Constraints

Filter meta-variables.

```yaml
rule:
  pattern: $FUNC($ARG)
constraints:
  FUNC:
    regex: ^(console|logger)$
  ARG:
    kind: string
```

### 5. Transformations

Manipulate meta-variables.

```yaml
rule:
  pattern: $OBJ.$METHOD($$$ARGS)
transform:
  UPPER_METHOD:
    replace:
      source: $METHOD
      replace: '(.*)'
      by: '\U$1'
fix: $OBJ.$UPPER_METHOD($$$ARGS)
```

---

## CLI Commands

### ast-grep run

**Basic search**:
```bash
ast-grep run -p 'pattern' -l language
```

**Search and replace**:
```bash
ast-grep run -p 'old' -r 'new' -l language

ast-grep run -p 'var $V = $VAL' -r 'const $V = $VAL' -l javascript
```

**Common flags**:
- `-p, --pattern <PATTERN>` - AST pattern
- `-r, --rewrite <FIX>` - Replacement
- `-l, --lang <LANG>` - Language
- `--selector <KIND>` - Node kind to extract
- `--strictness <LEVEL>` - cst/smart/ast/relaxed/signature
- `-i, --interactive` - Interactive mode
- `-U, --update-all` - Apply all changes
- `--json` - JSON output
- `-C, --context <NUM>` - Lines of context

**Advanced**:
```bash
# Debug pattern AST
ast-grep run -p 'pattern' -l language --debug-query

# With context
ast-grep run -p 'pattern' -C 3

# JSON output for piping
ast-grep run -p 'pattern' --json | jq '.'
```

### ast-grep scan

**Scan with project rules**:
```bash
ast-grep scan
ast-grep scan [PATHS]
```

**Single rule file**:
```bash
ast-grep scan --rule rule.yml
```

**Inline rules**:
```bash
ast-grep scan --inline-rules '
id: my-rule
language: JavaScript
rule:
  pattern: console.log($$$)
'
```

**Common flags**:
- `-c, --config <FILE>` - Config path (default: sgconfig.yml)
- `-r, --rule <FILE>` - Single rule file
- `--inline-rules <YAML>` - Inline rule
- `--filter <REGEX>` - Filter rules by regex
- `-i, --interactive` - Interactive fixes
- `--json` - JSON output

### ast-grep test

**Run tests**:
```bash
ast-grep test
```

**Common flags**:
- `-c, --config <CONFIG>` - Config path
- `-t, --test-dir <DIR>` - Test directory
- `-U, --update-all` - Update snapshots
- `-i, --interactive` - Interactive updates
- `--skip-snapshot-tests` - Skip snapshot checks

### ast-grep new

**Create project**:
```bash
ast-grep new
```

**Create rule**:
```bash
ast-grep new rule
```

**Create test**:
```bash
ast-grep new test
```

---

## Language Catalog

### C Examples

#### 1. Match Function Call

**Problem**: C function calls need context due to macro ambiguity.

```yaml
id: match-function-call
language: c
rule:
  pattern:
    context: $M($$$);
    selector: call_expression
```

**Example**:
```c
// Matches
test(2);
main();

// In context
int main() {
    test(2);  // ✓ Matches
}
```

#### 2. Method to Function Call

**Transform**: `obj.method(args)` → `method(&obj, args)`

```yaml
id: method_receiver
language: c
rule:
  pattern: $R.$METHOD($$$ARGS)
transform:
  MAYBE_COMMA:
    replace:
      source: $$$ARGS
      replace: '^.+'
      by: ', '
fix: $METHOD(&$R$MAYBE_COMMA$$$ARGS)
```

#### 3. Yoda Conditions

**Safety**: `if (x == 42)` → `if (42 == x)`

```yaml
id: yoda-condition
language: c
rule:
  pattern: $A == $B
  inside:
    kind: parenthesized_expression
    inside: {kind: if_statement}
constraints:
  B: {kind: number_literal}
fix: $B == $A
```

---

### C++ Examples

#### 1. Format String Security

**Fix**: `sprintf(buf, str)` → `sprintf(buf, "%s", str)`

```yaml
id: fix-format-security
language: Cpp
rule:
  pattern: $PRINTF($S, $VAR)
constraints:
  PRINTF: {regex: "^sprintf|fprintf$"}
  VAR:
    not:
      any:
        - {kind: string_literal}
        - {kind: concatenated_string}
fix: $PRINTF($S, "%s", $VAR)
```

#### 2. Find Struct Inheritance

```bash
ast-grep --lang cpp --pattern 'struct $NAME: $BASE { $$$BODY }'
```

---

### Go Examples

#### 1. Defer Anti-Pattern

**Problem**: Arguments evaluated immediately, not at defer time.

```yaml
rule:
  pattern: 'defer $A.$B(t, failpoint.$M($$$))'
  selector: defer_statement
```

**Bad**:
```go
defer require.NoError(t, failpoint.Disable("path"))  // ❌ Evaluated now
```

**Good**:
```go
defer func() {
    require.NoError(t, failpoint.Disable("path"))  // ✓ Evaluated at defer
}()
```

#### 2. Find Test Functions

```yaml
id: test-functions
language: go
rule:
  kind: function_declaration
  has:
    field: name
    regex: ^Test.*
```

#### 3. Match Function Calls

```yaml
rule:
  pattern:
    context: 'func t() { fmt.Println($A) }'
    selector: call_expression
```

#### 4. Match Package Import

```yaml
id: match-import
language: go
rule:
  kind: import_spec
  has:
    regex: github.com/specific/package
```

#### 5. Problematic JSON Tags

**Problem**: `json:"-,omitempty"` unmarshals with "-" key

```yaml
id: json-tag-dash
severity: error
rule:
  pattern: '`$TAG`'
  inside:
    kind: field_declaration
constraints:
  TAG:
    regex: 'json:"-,.*"'
```

---

### HTML Examples

#### 1. Upgrade Ant Design Vue

**Transform**: `:visible` → `:open` for a-modal/a-tooltip

```yaml
id: upgrade-ant-design-vue
language: HTML
utils:
  inside-tag:
    inside:
      kind: element
      stopBy: {kind: element}
      has:
        stopBy: {kind: tag_name}
        kind: tag_name
        pattern: $TAG_NAME
rule:
  kind: attribute_name
  regex: :visible
  matches: inside-tag
constraints:
  TAG_NAME:
    regex: a-modal|a-tooltip
fix: :open
```

#### 2. Extract i18n Keys

```yaml
id: extract-i18n
language: html
rule:
  kind: text
  pattern: $T
  not: {regex: '\{\{.*\}\}'}
fix: "{{ $('$T') }}"
```

---

### Java Examples

#### 1. No Unused Variables

```yaml
id: no-unused-vars
rule:
  kind: local_variable_declaration
  all:
    - has:
        has:
          kind: identifier
          pattern: $IDENT
    - not:
        precedes:
          stopBy: end
          has:
            stopBy: end
            any:
              - {kind: identifier, pattern: $IDENT}
              - {has: {kind: identifier, pattern: $IDENT, stopBy: end}}
fix: ''
```

#### 2. Find String Fields

```yaml
id: find-string-fields
language: java
rule:
  kind: field_declaration
  has:
    field: type
    regex: ^String$
```

---

### Kotlin Example

#### Clean Architecture Enforcement

**Prevent**: Domain layer importing from Data/Presentation layers

```yaml
id: import-dependency-violation
message: Import Dependency Violation
severity: error
rule:
  pattern: import $PATH
constraints:
  PATH:
    any:
      - regex: com\.example(\.\w+)*\.data
      - regex: com\.example(\.\w+)*\.presentation
files:
  - com/example/domain/**/*.kt
```

---

### Python Examples

#### 1. Migrate OpenAI SDK

```yaml
id: migrate-openai
language: python
# Transform import openai → from openai import Client
# Transform openai.Completion.create → client.completions.create
```

#### 2. Prefer Generator Expressions

```yaml
id: prefer-generator
language: python
rule:
  pattern: $FUNC([$EXPR for $VAR in $ITER])
constraints:
  FUNC:
    regex: ^(any|all|sum|min|max)$
fix: $FUNC($EXPR for $VAR in $ITER)
```

#### 3. Walrus Operator

```yaml
id: use-walrus
language: python
rule:
  pattern: |
    $VAR = $EXPR
    if $VAR:
        $$$BODY
fix: |
  if $VAR := $EXPR:
      $$$BODY
```

#### 4. Remove Async

```yaml
rule:
  any:
    - pattern: async def $FUNC($$$): $$$BODY
    - pattern: await $EXPR
# Remove async/await keywords
```

#### 5. Refactor pytest Fixtures

```yaml
rule:
  pattern: |
    @pytest.fixture
    def $NAME():
        $$$BODY
# Add type hints, rename
```

#### 6. Modernize Type Annotations

```yaml
rule:
  pattern: Optional[$TYPE]
fix: $TYPE | None
```

---

### Ruby Examples

#### 1. Migrate Action Filters

**Transform**: `before_filter` → `before_action`

```yaml
rule:
  any:
    - pattern: before_filter $$$ACTION
    - pattern: around_filter $$$ACTION
    - pattern: after_filter $$$ACTION
  has:
    pattern: $FILTER
    field: method
transform:
  NEW_ACTION:
    replace:
      source: $FILTER
      replace: _filter
      by: _action
fix: $NEW_ACTION $$$ACTION
```

#### 2. Prefer Symbol over Proc

```yaml
rule:
  pattern: $LIST.$ITER { |$V| $V.$METHOD }
constraints:
  ITER:
    regex: 'map|select|each'
fix: '$LIST.$ITER(&:$METHOD)'
```

---

### Rust Examples

#### 1. Avoid Duplicate Exports

```yaml
id: avoid-duplicate-export
language: rust
rule:
  all:
    - pattern: pub use $B::$C;
    - inside:
        kind: source_file
        has:
          pattern: pub mod $A;
    - has:
        pattern: $A
        stopBy: end
```

#### 2. Char Indices vs Enumerate

**Better**: `.char_indices()` gives byte offsets

```yaml
rule:
  pattern: $A.chars().enumerate()
fix: $A.char_indices()
```

#### 3. Count Digits Efficiently

```yaml
rule:
  pattern: $NUM.to_string().chars().count()
fix: $NUM.checked_ilog10().unwrap_or(0) + 1
```

#### 4. Remove indoc! Macro

```yaml
rule:
  pattern: indoc! { $STRING }
fix: $STRING
```

---

### TSX/React Examples

#### 1. Unnecessary useState Type

```yaml
rule:
  pattern: useState<$TYPE>($INIT)
# Remove type annotation when inferable
```

#### 2. Avoid && Short-Circuit

```yaml
id: jsx-short-circuit
language: Tsx
rule:
  kind: jsx_expression
  has:
    pattern: $A && $B
  not:
    inside:
      kind: jsx_attribute
fix: "{$A ? $B : null}"
```

#### 3. Rewrite MobX Style

```yaml
rule:
  pattern: export const $COMP = observer($FUNC)
fix: |-
  const Base$COMP = $FUNC
  export const $COMP = observer(Base$COMP)
```

#### 4. Avoid Unnecessary Hooks

```yaml
utils:
  hook_call:
    has:
      kind: call_expression
      regex: ^use
      stopBy: end
rule:
  pattern: function $FUNC($$$) { $$$BODY }
constraints:
  FUNC: {regex: ^use }
  BODY: {not: {matches: hook_call}}
```

#### 5. Remove useCallback/memo

```yaml
rule:
  any:
    - pattern: useCallback($FN, $$$)
    - pattern: memo($FN, $$$)
fix: $FN
```

---

### TypeScript Examples

#### 1. Find Imports Without Extension

```yaml
id: find-import-no-ext
language: js
rule:
  regex: "/[^.]+[^/]$"
  kind: string_fragment
  any:
    - inside:
        stopBy: end
        kind: import_statement
    - inside:
        stopBy: end
        kind: call_expression
        has:
          field: function
          regex: "^import$"
```

#### 2. Migrate XState v4→v5

```yaml
id: migrate-xstate
utils:
  FROM_XS: {kind: import_statement, has: {kind: string, regex: xstate}}
  XS_EXPORT:
    kind: identifier
    inside: {has: {matches: FROM_XS}, stopBy: end}
rule: {regex: ^Machine|interpret$, pattern: $IMPT, matches: XS_EXPORT}
transform:
  STEP1:
    replace: {by: create$1, replace: (Machine), source: $IMPT}
  FINAL:
    replace: {by: createActor, replace: interpret, source: $STEP1}
fix: $FINAL
```

#### 3. No await in Promise.all

```yaml
id: no-await-promise-all
language: TypeScript
rule:
  pattern: Promise.all($A)
  has:
    pattern: await $_
    stopBy: end
```

#### 4. No Console Except Catch

```yaml
rule:
  pattern: console.$METHOD($$$)
  not:
    inside:
      kind: catch_clause
```

#### 5-9. Additional TypeScript patterns

- Find import usage patterns
- Chai assertion migration
- Barrel import optimization
- Angular decorator validation
- Import identifier extraction

---

### YAML Example

#### Detect Host/Port Config

```yaml
id: detect-host-port
message: You are using $HOST on Port $PORT
severity: error
rule:
  any:
    - pattern: |
        port: $PORT
    - pattern: |
        host: $HOST
```

---

## Common Patterns Library

### Find All Function Calls

```yaml
# JavaScript/TypeScript
rule:
  kind: call_expression

# Python
rule:
  kind: call

# Rust
rule:
  kind: call_expression
```

### Replace Method Signatures

```yaml
rule:
  pattern: function $NAME($$$OLD_PARAMS) { $$$BODY }
fix: function $NAME($$$NEW_PARAMS) { $$$BODY }
```

### Remove Unused Imports

```yaml
rule:
  pattern: import $NAME from '$PATH'
  not:
    precedes:
      stopBy: end
      has:
        kind: identifier
        pattern: $NAME
fix: ''
```

### Refactor Async/Await

```yaml
# Add await
rule:
  pattern: $PROMISE.then($CALLBACK)
fix: await $PROMISE

# Remove await
rule:
  pattern: await $EXPR
fix: $EXPR
```

### Update Type Annotations

```yaml
# TypeScript: any → unknown
rule:
  pattern: : any
fix: : unknown

# Python: List[T] → list[T]
rule:
  pattern: List[$T]
fix: list[$T]
```

### Security Fixes

```yaml
# Prevent eval usage
rule:
  pattern: eval($CODE)
message: Using eval() is dangerous

# Require parameterized queries
rule:
  pattern: execute("$SQL" + $VAR)
message: Use parameterized queries
```

---

## Best Practices

### 1. Pattern Selection

**Use `pattern` when**:
- Matching specific code structure
- Need meta-variable capture
- Code is unambiguous

**Use `kind` when**:
- Matching AST node type
- Don't care about exact syntax
- Need to match multiple variants

**Use `regex` when**:
- Matching text patterns
- Name conventions (e.g., `^test.*`)
- Combined with `kind` for precision

### 2. Performance Tips

**Be Specific**:
```yaml
# Slow - too broad
rule:
  regex: foo

# Fast - specific kind
rule:
  kind: identifier
  regex: ^foo$
```

**Use stopBy**:
```yaml
# Slow - searches entire tree
rule:
  inside:
    pattern: class $NAME { $$$ }

# Fast - stops early
rule:
  inside:
    pattern: class $NAME { $$$ }
    stopBy: end
```

### 3. Rule Organization

```yaml
# Use utils for reusable patterns
utils:
  is-test-file:
    pattern: describe($$$)
  is-react-component:
    pattern: function $NAME() { return <$$$ /> }

rule:
  matches: is-react-component
  has:
    matches: is-test-file
```

### 4. Testing Strategy

**Test file structure**:
```yaml
# rule-tests/my-rule-test.yml
id: my-rule
valid:
  - 'const x = 1'
invalid:
  - 'var x = 1'
```

**Run tests**:
```bash
ast-grep test
ast-grep test -U  # Update snapshots
```

### 5. CI/CD Integration

**GitHub Actions**:
```yaml
name: Lint
on: [push, pull_request]
jobs:
  ast-grep:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v2
      - run: cargo install ast-grep
      - run: ast-grep scan
```

**Pre-commit Hook**:
```bash
#!/bin/sh
ast-grep scan --error-only
```

### 6. Language-Specific Tips

**JavaScript/TypeScript**:
- Use `context` for ambiguous expressions
- Prefer `kind: call_expression` over pattern for calls
- Handle both `js` and `tsx` variants

**Python**:
- Consider indentation in patterns
- Use multiline patterns with `|`
- Be aware of Python 2 vs 3 differences

**Rust**:
- Match both `fn` and `async fn`
- Consider lifetime annotations
- Handle both `struct` and `enum`

**Go**:
- Use `context` for function calls
- Be aware of receiver methods
- Handle both `interface` and `struct`

### 7. Debugging Patterns

```bash
# View pattern AST
ast-grep run -p 'pattern' --debug-query=pattern

# View CST
ast-grep run -p 'pattern' --debug-query=cst

# Test strictness levels
ast-grep run -p 'pattern' --strictness cst
ast-grep run -p 'pattern' --strictness smart
ast-grep run -p 'pattern' --strictness relaxed
```

### 8. Error Handling

**Common Issues**:

1. **Pattern not valid code**
   ```yaml
   # Wrong - invalid syntax
   pattern: $LEFT $OP $RIGHT

   # Right - valid expression
   pattern: $LEFT + $RIGHT
   ```

2. **Missing language**
   ```bash
   # Wrong
   ast-grep run -p 'pattern'

   # Right
   ast-grep run -p 'pattern' -l javascript
   ```

3. **Ambiguous pattern**
   ```yaml
   # Wrong - could be macro or function
   pattern: test($A)

   # Right - use context
   pattern:
     context: 'fn main() { test($A) }'
     selector: call_expression
   ```

---

## Quick Reference Card

### Meta-Variables
- `$VAR` - single node
- `$$$ARGS` - multiple nodes
- `$_` - non-capturing

### Rule Types
- **Atomic**: `pattern`, `kind`, `regex`
- **Relational**: `inside`, `has`, `follows`, `precedes`
- **Composite**: `all`, `any`, `not`, `matches`

### CLI Commands
- `run` - search/replace
- `scan` - project rules
- `test` - test rules
- `new` - scaffolding

### Common Flags
- `-p` - pattern
- `-r` - rewrite
- `-l` - language
- `-i` - interactive
- `-U` - update all
- `-C` - context lines
- `--json` - JSON output

---

## Supported Languages

Bash, C, C++, C#, CSS, Elixir, Go, Haskell, HTML, Java, JavaScript, JSON, Kotlin, Lua, Nix, PHP, Python, Ruby, Rust, Scala, Solidity, Swift, TypeScript, TSX, YAML

---

## Resources

- **Website**: https://ast-grep.github.io/
- **GitHub**: https://github.com/ast-grep/ast-grep
- **Playground**: https://ast-grep.github.io/playground.html
- **Discord**: https://discord.com/invite/4YZjf6htSQ

---

*Generated for LLM Code Agents - Optimized for quick reference and code generation tasks*
