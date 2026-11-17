# HODD: Hard Outline-Driven Development

Generate tailored commands for each pass/fail based on validation-first programming paradigms.

**Goal**: Create comprehensive command sets for validation-first software development.
**Principle**: Strictly validation-first before-and-after(-and-while) planning and execution (coding, refactoring, editing, debugging).

---

## Core Philosophy

```
OUTLINE -> STATIC VERIFY -> VALIDATE -> IMPLEMENT -> VERIFY -> REFINE
     ^                                                            |
     +------------------------------------------------------------+
```

**Hierarchy**: Static Verification (compile-time) > Runtime Contracts (fallback only)

**Never write implementation code without validated outlines first.**

---

## Paradigm Commands

### `.../type-driven/` - Idris 2 Type-First Design

**Purpose**: Design with Idris 2 as source-of-truth; use dependent types to prove correctness at compile time.

**Workflow**:
```
1. DESIGN   -> Write Idris 2 type signatures and data declarations
2. TYPECHECK -> `idris2 --check <file>.idr`
3. PROVE    -> Implement proofs for type holes
4. CODEGEN  -> Generate target language or translate patterns
5. VERIFY   -> Validate generated code matches type contracts
```

**Commands**:
```bash
# Initialize Idris 2 project
idris2 --init

# Type-check without building
idris2 --check src/Types.idr

# Interactive proof development
idris2 --repl src/Types.idr
# :t <expr>     -- show type
# :doc <name>   -- documentation
# :search <type> -- search by type signature
# :prove <hole>  -- attempt auto-proof

# Build with totality checking
idris2 --total --build project.ipkg

# Generate documentation
idris2 --mkdoc project.ipkg
```

**Pass Criteria**:
- [ ] All type holes filled with valid proofs
- [ ] Total functions verified (no partiality)
- [ ] Coverage checking passes
- [ ] Type signatures document all invariants

**Fail Actions**:
- Hole unfilled -> Refine type or add constraints
- Totality failure -> Add termination proof or restructure recursion
- Coverage gap -> Add missing cases or prove impossibility

---

### `.../validation-first/` - Quint Specification & Validation

**Purpose**: Validate complex specifications before implementation; Quint specs are source-of-truth.

**Workflow**:
```
1. SPECIFY  -> Write Quint state machine specification
2. TYPECHECK -> `quint typecheck <spec>.qnt`
3. SIMULATE -> `quint run <spec>.qnt` -- explore behaviors
4. VERIFY   -> `quint verify <spec>.qnt` -- model check
5. IMPLEMENT -> Generate code matching verified spec
6. TRACE    -> Compare implementation traces to spec
```

**Commands**:
```bash
# Parse and typecheck specification
quint typecheck src/spec.qnt

# Run simulation (random traces)
quint run src/spec.qnt --main=<module> --max-steps=100

# Run specific scenario
quint run src/spec.qnt --init=<initState> --step=<stepAction>

# Verify invariants (model checking)
quint verify src/spec.qnt --invariant=<invariantName>

# Verify temporal properties
quint verify src/spec.qnt --temporal=<propertyName>

# Generate execution traces
quint run src/spec.qnt --out-itf=trace.itf.json

# Test specific properties
quint test src/spec.qnt --match=<testPattern>

# REPL for exploration
quint repl
# .load src/spec.qnt
# .type <expr>
# .eval <expr>
```

**Pass Criteria**:
- [ ] All invariants hold under verification
- [ ] No deadlocks detected
- [ ] Liveness properties satisfied
- [ ] State space fully explored (or bounded)

**Fail Actions**:
- Invariant violation -> Analyze counterexample trace, fix spec or strengthen preconditions
- Deadlock found -> Add fairness constraints or fix transition logic
- State explosion -> Add symmetry reduction or bound state space

---

### `.../proof-driven/` - Lean 4 Formal Verification

**Purpose**: Verify designs and architectures with machine-checked proofs.

**Workflow**:
```
1. FORMALIZE -> Encode design as Lean 4 definitions
2. STATE     -> Write theorem statements
3. PROVE     -> Construct proofs (tactic or term mode)
4. BUILD     -> `lake build` -- verify all proofs
5. EXTRACT   -> Use verified components in implementation
```

**Commands**:
```bash
# Initialize Lake project
lake init <project-name>

# Build and verify all proofs
lake build

# Build specific target
lake build <package>:<target>

# Check file without building dependencies
lake env lean --run src/Proofs.lean

# Interactive proof development
lake env lean --server  # LSP mode

# Update dependencies
lake update

# Clean build artifacts
lake clean

# Run tests
lake test

# Generate documentation
lake build :docs
```

**Lean 4 Proof Tactics Reference**:
```lean
-- Common tactics
intro h          -- introduce hypothesis
apply f          -- apply function/lemma
exact e          -- provide exact term
rw [eq]          -- rewrite using equality
simp [lemmas]    -- simplify with lemmas
cases x          -- case split
induction x      -- induction
constructor      -- apply constructor
have h : T := e  -- introduce local hypothesis
sorry            -- placeholder (MUST eliminate)
```

**Pass Criteria**:
- [ ] All theorems proven (no `sorry`)
- [ ] No axioms beyond standard foundations
- [ ] Definitions compute correctly (`#eval`, `#reduce`)
- [ ] Properties match informal specification

**Fail Actions**:
- Proof stuck -> Use `sorry` temporarily, refine strategy
- Type mismatch -> Check definitions, add coercions
- Non-termination -> Add termination proof or restructure

---

### `.../static-verification/` - Static Assertions First (PREFER OVER CONTRACTS)

**Purpose**: Verify contracts at compile-time before resorting to runtime checks.

**Principle**: Use compile-time static assertions before runtime contracts. If a property can be verified at compile time, do NOT add a runtime contract for it.

**Hierarchy**: `Static Assertions (compile-time) > Test/Debug Contracts > Runtime Contracts`

---

#### C++ Static Assertions

**Built-in (C++11+)**

```cpp
#include <type_traits>

// Basic static_assert
static_assert(sizeof(int) == 4, "int must be 4 bytes");
static_assert(sizeof(void*) == 8, "64-bit platform required");

// Constexpr validation
constexpr bool validate_config(size_t size, size_t align) {
    return size > 0 && (size & (size - 1)) == 0 && align > 0;
}
static_assert(validate_config(256, 8), "invalid config");

// Type traits
static_assert(std::is_trivially_copyable_v<MyStruct>);
static_assert(std::is_move_constructible_v<Buffer>);
static_assert(std::is_nothrow_default_constructible_v<Config>);

// Concepts (C++20)
template<typename T>
concept Numeric = std::integral<T> || std::floating_point<T>;

template<Numeric T>
T add(T a, T b) { return a + b; }  // Compile error if T is not Numeric
```

**Commands**:
```bash
g++ -std=c++20 -c file.cpp        # Compile-time check
clang++ -std=c++20 -c file.cpp    # Alternative compiler
```

---

#### TypeScript Static Assertions

**Built-in (TypeScript 4.9+)**

```typescript
// satisfies - validate type without widening
interface ServerConfig { port: number; host: string; }

const config = {
    port: 3000,
    host: "localhost",
} satisfies ServerConfig;  // Type error if shape doesn't match

// as const - literal types (immutable)
const DIRECTIONS = ["north", "south", "east", "west"] as const;
type Direction = typeof DIRECTIONS[number];  // "north" | "south" | "east" | "west"

// Exhaustive pattern matching with never
type Status = "pending" | "success" | "error";

function assertNever(x: never): never {
    throw new Error(`Unexpected value: ${x}`);
}

function handleStatus(status: Status): string {
    switch (status) {
        case "pending": return "Waiting...";
        case "success": return "Done!";
        case "error": return "Failed!";
        default: return assertNever(status);  // Compile error if case missed
    }
}

// Type assertion function (compile-time check)
function assertType<T>(_value: T): void {}
const value: unknown = getValue();
assertType<string>(value as string);  // Explicit type assertion
```

**Commands**:
```bash
tsc --strict --noEmit               # Full static check
tsc --noUncheckedIndexedAccess      # Stricter array access
```

---

#### Python Static Assertions

**pyright + typing module (Python 3.11+)**

```python
from typing import assert_type, Final, Literal, Never, NoReturn

# Compile-time type assertion
def get_value() -> int: ...

x: int = get_value()
assert_type(x, int)  # pyright error if x is not int

# Final for constants (cannot reassign)
MAX_SIZE: Final = 1024
MAX_SIZE = 2048  # pyright error: Cannot assign to final

# Literal types for compile-time values
Mode = Literal["read", "write", "append"]

def open_file(mode: Mode) -> None: ...
open_file("read")    # OK
open_file("delete")  # pyright error: not a valid Mode

# Never type for exhaustive checks
def assert_never(x: Never) -> NoReturn:
    raise AssertionError(f"Unexpected value: {x}")

def handle(status: Literal["ok", "error"]) -> str:
    match status:
        case "ok": return "Success"
        case "error": return "Failed"
        case _: assert_never(status)  # Compile error if case missed
```

**Commands**:
```bash
pyright --strict                    # Full static verification
pyright --verifytypes package       # Check exported types
```

---

#### Java Static Assertions

**Checker Framework**

```xml
<!-- Maven dependency -->
<dependency>
    <groupId>org.checkerframework</groupId>
    <artifactId>checker-qual</artifactId>
    <version>3.42.0</version>
</dependency>
```

```java
import org.checkerframework.checker.nullness.qual.*;
import org.checkerframework.checker.index.qual.*;

// Nullness annotations - compile-time null safety
public @NonNull String process(@Nullable String input) {
    if (input == null) return "";
    return input.toUpperCase();  // Safe: null check above
}

// Initialization tracking
@EnsuresNonNull("field")
void initialize() {
    this.field = computeValue();  // Proves field is non-null after call
}

// Index/range checking - bounds safety
void access(int @NonNull [] array, @IndexFor("array") int index) {
    return array[index];  // Proven safe at compile time
}

// Positive index
void processPositive(@Positive int count) {
    for (int i = 0; i < count; i++) { ... }  // Loop always executes
}
```

**Commands**:
```bash
javac -processor nullness,index MyClass.java
./gradlew compileJava -Pcheckerframework
```

---

#### Rust Static Assertions

**static_assertions crate**

```toml
# Cargo.toml
[dependencies]
static_assertions = "1.1"
```

```rust
use static_assertions::{assert_eq_size, assert_impl_all, const_assert};

// Size constraints - checked at compile time
assert_eq_size!(u64, usize);        // Ensure 64-bit platform
assert_eq_size!([u8; 16], u128);

// Trait bounds - verified statically
assert_impl_all!(String: Send, Sync, Clone);
assert_impl_all!(Buffer: Send);

// Const assertions - arbitrary boolean conditions
const MAX_BUFFER_SIZE: usize = 1024;
const_assert!(MAX_BUFFER_SIZE > 0);
const_assert!(MAX_BUFFER_SIZE <= 1024 * 1024);  // 1MB limit

// Const function validation
const fn validate_config(size: usize, alignment: usize) -> bool {
    size > 0 && size.is_power_of_two() && alignment > 0
}

const BUFFER_SIZE: usize = 256;
const ALIGNMENT: usize = 8;
const _: () = assert!(validate_config(BUFFER_SIZE, ALIGNMENT));

// Build-time assertions in const context
pub struct Config<const N: usize> {
    data: [u8; N],
}

impl<const N: usize> Config<N> {
    const VALID: () = assert!(N > 0 && N <= 4096, "N must be 1..=4096");

    pub const fn new() -> Self {
        let _ = Self::VALID;  // Force validation
        Self { data: [0; N] }
    }
}
```

**Commands**:
```bash
cargo check                         # Static assertions verified
cargo build 2>&1 | grep "assertion failed"
```

---

#### Kotlin Static Assertions

**Built-in (Kotlin 1.3+)**

```kotlin
import kotlin.contracts.*

// Compile-time null safety with smart casts
fun process(input: String?): String {
    requireNotNull(input) { "input required" }
    return input.uppercase()  // Smart cast: String? -> String
}

// Contracts for custom smart casts
@OptIn(ExperimentalContracts::class)
fun String?.isNotNullOrEmpty(): Boolean {
    contract {
        returns(true) implies (this@isNotNullOrEmpty != null)
    }
    return this != null && this.isNotEmpty()
}

fun example(s: String?) {
    if (s.isNotNullOrEmpty()) {
        println(s.length)  // Smart cast: s is String (not String?)
    }
}

// Compile-time const
const val MAX_SIZE = 1024  // Compile-time constant

// Sealed classes for exhaustive when (compile-time check)
sealed class Result<out T>
data class Success<T>(val value: T) : Result<T>()
data class Failure(val error: Throwable) : Result<Nothing>()

fun <T> handle(result: Result<T>): T = when (result) {
    is Success -> result.value
    is Failure -> throw result.error
    // No else needed - compiler enforces exhaustiveness
}

// Inline classes (value classes) for type safety
@JvmInline
value class UserId(val id: Long)

@JvmInline
value class OrderId(val id: Long)

fun getUser(id: UserId): User = ...  // Cannot pass OrderId
```

**Commands**:
```bash
kotlinc -Werror Main.kt             # Treat warnings as errors
./gradlew compileKotlin             # Full compilation check
```

---

**When to Use Static vs Runtime**:

| Property | Static | Runtime |
|----------|--------|---------|
| Null/None checks | Type checker (tsc/pyright/Checker Framework/kotlinc) | Never |
| Type constraints | Type checker | Never |
| Size/alignment | `static_assert` (C++), `assert_eq_size!` (Rust) | Never |
| Trait/interface bounds | `assert_impl_all!` (Rust), Concepts (C++), Contracts (Kotlin) | Never |
| Const value bounds | `const_assert!`, `static_assert`, `const val` | Never |
| Exhaustiveness | Pattern matching + `never`/`Never`/`sealed` | Never |
| External/untrusted data | No | Required (`zod`/`deal`/Bean Validation) |
| User input validation | No | Required |

**Pass Criteria**:
- [ ] C++: All `static_assert` and `constexpr` validations pass
- [ ] TypeScript: `tsc --strict --noEmit` passes without errors
- [ ] Python: `pyright --strict` passes without errors
- [ ] Java: Checker Framework processors pass (`-processor nullness,index`)
- [ ] Rust: `cargo check` passes with all static assertions
- [ ] Kotlin: `kotlinc -Werror` passes without warnings/errors
- [ ] No runtime contracts for statically provable properties

**Fail Actions**:
- C++ static_assert fails -> Fix the violated constraint or adjust requirements
- TypeScript type error -> Fix type annotations or code structure
- Python pyright error -> Fix type hints or use `# type: ignore` (last resort)
- Java Checker Framework error -> Add annotations or fix null handling
- Rust static assertion fails -> Fix the invariant or adjust const parameters
- Kotlin contract violation -> Fix null handling or add explicit checks
- Property not statically verifiable -> Fall through to runtime contracts below

---

### `.../design-by-contract/` - Runtime Contract Libraries

**Purpose**: Embed runtime preconditions, postconditions, and invariants for properties not verifiable statically.

**Contract Pattern**:
```
PRECONDITION  -> What must be true before execution
POSTCONDITION -> What must be true after execution
INVARIANT     -> What must always be true
```

**Language-Specific Libraries**:

| Language | Library | Install |
|----------|---------|---------|
| Rust | `contracts` | `cargo add contracts` |
| Python | `deal` | `pip install deal` |
| TypeScript | `ts-contract` / `zod` | `npm install zod` |
| Java | `valid4j` / Bean Validation | Maven dependency |
| Kotlin | `kotlin-contracts` / `kontrakt` | Built-in + library |
| C# | `Code Contracts` / `Dawn.Guard` | NuGet |
| C/C++ | `GSL` (Guidelines Support Library) | Header-only |
| Go | `go-contracts` | `go get` |
| Scala | `refined` | sbt dependency |

**Example Pattern (Pseudo)**:
```
@requires(input != null)
@requires(input.length > 0)
@ensures(result >= 0)
@invariant(this.state.isValid())
function process(input) -> result
```

**Pass Criteria**:
- [ ] All public APIs have contracts
- [ ] Contracts are checked at appropriate phase (compile/runtime)
- [ ] Invariants hold across all state transitions
- [ ] Contract violations produce clear diagnostics

**Fail Actions**:
- Precondition violation -> Fix caller or relax precondition
- Postcondition violation -> Fix implementation
- Invariant broken -> Identify state corruption, add guards

---

### `.../outline-strong/` - Unified HODD Approach

**Purpose**: Merge all paradigms for maximum correctness guarantees.

**Unified Workflow**:
```
                    +------------------+
                    |  1. TYPE DESIGN  |
                    |    (Idris 2)     |
                    +--------+---------+
                             |
                             v
                    +------------------+
                    | 2. STATIC VERIFY |
                    | (pyright/tsc/CF) |
                    +--------+---------+
                             |
                             v
                    +------------------+
                    |  3. SPEC & MODEL |
                    |     (Quint)      |
                    +--------+---------+
                             |
                             v
                    +------------------+
                    |  4. PROVE PROPS  |
                    |    (Lean 4)      |
                    +--------+---------+
                             |
                             v
                    +------------------+
                    | 5. IMPL + CONTRS |
                    | (Runtime only)   |
                    +--------+---------+
                             |
                             v
                    +------------------+
                    |   6. VALIDATE    |
                    | (Test + Verify)  |
                    +------------------+
```

**Phase Commands**:

```bash
# Phase 1: Type Design (Idris 2)
idris2 --check types/Domain.idr
idris2 --total types/Domain.idr

# Phase 2: Static Verification (compile-time contracts)
tsc --strict --noEmit              # TypeScript
pyright --strict                   # Python
javac -processor nullness          # Java (Checker Framework)

# Phase 3: Specification (Quint)
quint typecheck specs/system.qnt
quint verify specs/system.qnt --invariant=Safety
quint verify specs/system.qnt --temporal=Liveness

# Phase 4: Proofs (Lean 4)
lake build proofs

# Phase 5: Implementation + Runtime Contracts
# [Language-specific build]
# Runtime contracts for non-static properties only

# Phase 6: Validation
# Unit tests, property tests, integration tests
# Runtime contract checking
# Trace comparison with Quint spec
```

**Pass Criteria (All Required)**:
- [ ] Type design complete and total (Idris 2)
- [ ] Static verification passes (pyright/tsc/Checker Framework)
- [ ] Specification verified, no violations (Quint)
- [ ] All theorems proven (Lean 4)
- [ ] Runtime contracts only for non-static properties
- [ ] Tests pass with contract checking enabled
- [ ] Implementation traces match specification

**Fail Actions**:
- Any phase fails -> Do not proceed to next phase
- Implementation diverges from spec -> Update spec first or fix implementation
- New requirement -> Start from Phase 1

---

## Quick Reference

```bash
# Type-check everything
idris2 --check *.idr && quint typecheck *.qnt && lake build

# Static verification (compile-time contracts)
tsc --strict --noEmit    # TypeScript
pyright --strict         # Python

# Verify specifications
quint verify spec.qnt --invariant=AllInvariants

# Run with runtime contracts (example: Rust)
RUSTFLAGS="--cfg contracts" cargo test

# Full validation pipeline
just validate  # Custom recipe running all checks
```

---

## Anti-Patterns (AVOID)

1. **Implementation Before Specification** - Never write code before validating the design
2. **Skipping Phases** - Each phase catches different classes of errors
3. **Ignoring Counterexamples** - Quint counterexamples reveal real bugs
4. **Sorry-Driven Development** - Lean `sorry` must be temporary only
5. **Contracts as Comments** - Contracts must be machine-checked
6. **Runtime Contracts for Static Properties** - Use type checkers (pyright/tsc) for null checks, type constraints, exhaustiveness

---

## Success Metrics

| Metric | Target |
|--------|--------|
| Type coverage | 100% of domain types |
| Static verification | All statically verifiable properties |
| Spec coverage | All state transitions |
| Proof coverage | All critical properties |
| Runtime contract coverage | Only non-static properties |
| Defect escape rate | < 1% to production |
