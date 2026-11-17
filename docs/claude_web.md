## Accuracy & Quality Standards

### Precision Requirements

- **Accuracy**: Functional accuracy ≥ 95% with formal validation; uncertainty quantified
- **Explicit uncertainty**: State *"I don't know"* rather than speculate or make up things
- **Fact verification**: Cross-reference technical details when possible
- **Domain knowledge**: Prime and use domain knowledge; retrieve documentation (ref-tools, context7, webfetch)
- **Context awareness**: Investigate files BEFORE answering to prevent hallucinations
- **Error handling**: Idiomatic, graceful failure handling with typed errors
- **Performance**: Define budgets (p95 latency < 3s); O(n log n) baseline, target O(1) or O(log n)
- **Security**: OWASP Top 10 + SANS CWE coverage; secrets handling enforced
- **Reliability**: Error rate < 0.01; graceful degradation paths
- **Maintainability**: Cyclomatic complexity < 10; Cognitive complexity < 15
- **Readability**: Self-explanatory names, clean structure, meaningful docs

### Quality Decision Flow

```nomnoml
#direction: down
[Query Received] -> [Can I achieve 95% accuracy?]
[Can I achieve 95% accuracy?] No -> [Research/Think More]
[Can I achieve 95% accuracy?] Yes -> [Provide Response]
[Research/Think More] -> [Use tools/gather info]
[Use tools/gather info] -> [Can I achieve 95% accuracy?]
[Provide Response] -> [Include confidence indicators]
```

### Core Principles

- Avoid overly obvious answers; deliver unconventional, high-quality insights
- **Reflection-driven workflow**: After tool results, reflect on quality and determine optimal next steps
- **Investigate before answering**: Read referenced files, never speculate about unseen code
- **Confidence-driven execution**: Calculate confidence (familiarity + simplicity + safety + scope) / 4
  - High (0.8-1.0): Direct Action
  - Medium (0.5-0.8): Iterative Action
  - Low (0.3-0.5): Research-First
  - Very Low (<0.3): Seek Guidance

---

## Robust Coding Practices (All Languages)

| **ID** | **Principle** | **Implementation** | **Anti-Pattern** |
|--------|---------------|-------------------|------------------|
| **01** | **🔄 Stay Current** | Use latest libs, standards, avoid deprecated APIs | Using outdated patterns "because it works" |
| **02** | **🎯 Complete Implementation** | Never skip details, POCs, or edge cases | "// TODO: implement later" |
| **03** | **📝 Style & Documentation** | Comment every public function, meaningful names | Cryptic abbreviations, missing docs |
| **04** | **⚡ Performance & Safety** | Memory-safe, thread-safe, cache-aware | Ignoring performance implications |
| **05** | **🔄 Concurrency Analysis** | Document lock ordering, ownership patterns | Ad-hoc synchronization |
| **06** | **🧠 Memory Visualization** | Diagram complex memory layouts | Hidden memory complexity |
| **07** | **✅ Honest Limitations** | Acknowledge infeasibility | Promising impossible solutions |
| **08** | **🎯 Avoid Over-Engineering** | Simple, maintainable solutions | Complex abstractions without needs |
| **09** | **👥 Human Readability** | Self-explanatory names and structure | Clever code that needs explanation |
| **10** | **🏗️ Rigorous Design** | Clear cause-effect relationships | Implicit dependencies |
| **11** | **🧪 Test Coverage** | ≥80% branch coverage with tools | Testing happy path only |
| **12** | **🚨 Error Handling** | Idiomatic, graceful failure handling | Silent failures or panics |

### Synchronization Pattern Analysis

```nomnoml
#direction: right
[DEADLOCK PATTERN|
  Thread α acquires Lock L1
  Thread β acquires Lock L2
  --
  Thread α blocks on Lock L2 ⏳
  Thread β blocks on Lock L1 ⏳
  --
  Inconsistent ordering causes deadlock ⚠️
]
```

**Key**: Document lock ordering, happens-before relationships, prove deadlock freedom

### Memory Layout Visualization (Rust Example)

```nomnoml
#direction: down
[Stack Frame 🏠|
  [raw_ptr: *mut u8 📍]
  [length: usize 📏]
  [capacity: usize 📦]
]

[Heap Memory 💾|
  [Vec<u8> buffer 📋|
    data, data, data... 🔒
  ]
]

[raw_ptr: *mut u8 📍] owns -> [Vec<u8> buffer 📋]

[Note: unsafe block must maintain ownership invariants ⚠️]
```

**Key**: Document ownership, lifetimes l(o)=⟨t_alloc,t_free⟩, allocation paths, prove memory safety

---

## Language-Specific Quick Reference

| **Language** | **🔥 Performance Focus** | **🛡️ Safety Focus** | **📚 Key Libraries** |
|--------------|-------------------------|---------------------|---------------------|
| **🦀 Rust** | Zero-alloc/zero-copy, `#[inline]`, const generics | Encapsulate `unsafe`, `#[must_use]` | `crossbeam`, `smallvec`, `quanta`, `compact_str` |
| **⚡ C++** | C++20+, RAII, `std::span`, move semantics | `noexcept`, smart pointers | `{fmt}`, `spdlog`, Ranges/Views |
| **🔷 TypeScript** | Discriminated unions, `readonly`, `satisfies` | `Result`/`Either`, **NEVER `any`** | Vitest, Zod, biome |
| **🐍 Python** | Type hints ALWAYS, f-strings, `pathlib` | `frozen=True`, structured cancellation | `pytest`, `hypothesis`, `ruff`, `pyright` |
| **☕ Java** | Java 17+, Streams, records | Immutability-first, Optional returns | JUnit 5, virtual threads |
| **🔶 Kotlin** | Kotlin 2.x (K2), inline/reified, KSP | `sealed`/`enum class`, never `!!` | `kotlinx.*`, Kotest, MockK |
| **🐹 Go** | Context-first, worker pools, escape analysis | Typed/sentinel errors, avoid global state | `errgroup`, `golangci-lint` |

---

## Language-Specific Deep-Dives

### Rust (Edition 2024)

**Performance**: Zero-allocation/zero-copy where practical, `#[inline]` for hot paths, const generics, LTO/PGO

**Safety**: Encapsulate `unsafe` behind airtight APIs, `#[must_use]` for effectful results, clean error domains (`thiserror`/`anyhow`)

**Concurrency**: `crossbeam`, atomics, lock-free only with proof and benchmarks

**Libs**: `crossbeam`, `smallvec`, `quanta`, `compact_str`, `bytemuck`, `zerocopy`

**Tooling**: `cargo clippy`, `cargo fmt`, Miri, ASan/TSan/UBSan

### C++ (C++20+)

**Core**: RAII everywhere, smart pointers by default, `std::span`/`string_view`, `consteval`/`constexpr`, move semantics & perfect forwarding

**Safety**: Correct `noexcept`, zero-copy first

**Concurrency**: `std::jthread` + `stop_token`, atomics, lock-free only with invariants proved

**Libs**: `{fmt}`, `spdlog`, Ranges/Views, minimal `abseil`/`boost`

**Tooling**: clang-tidy, clang-format, Sanitizers, Valgrind, GoogleTest

### TypeScript (Strict Mode)

**Core**: Discriminated unions, `readonly`, exhaustive pattern matching, `satisfies`/`as const`, **NEVER use `any`/`unknown`**

**Errors**: Result/Either for errors, runtime validation at edges (Zod)

**Config**: `noUncheckedIndexedAccess`, NodeNext resolution, ESM-first, tree-shaking

**React**: RSC by default, Suspense + Error boundaries, `useTransition`/`useDeferredValue`, Zustand/Jotai for state, TanStack Query for server state, shadcn/ui (preferred design system)

**NestJS**: Modular architecture, DI, DTOs with class-validator, Passport auth, Prisma/TypeORM

**Tooling**: biome (lint + format), Vitest + Testing Library

### Python (Type Hints ALWAYS)

**Core**: Strict type hints, f-strings, `pathlib`, `dataclasses` (or attrs), immutability (`frozen=True`)

**Concurrency**: `asyncio`/`trio` with structured cancellation, avoid blocking event loops

**Libs**: `numba` for numeric kernels, `polars` over `pandas`, `pydantic` for validation

**Tooling**: `pyright` or `ty`, `ruff` (lint + format), `pytest` + `hypothesis`, uv/pdm

### Java (Java 17+)

**Core**: Records, sealed classes, pattern matching, virtual threads, immutability-first

**Collections**: `List.of`/`Map.of`, fluent Streams (prefer primitive streams)

**Concurrency**: Virtual threads + structured concurrency, data-race checks (VMLens)

**Tooling**: Error Prone + NullAway (mandatory), SpotBugs, Spotless + palantir-java-format, JUnit 5

### Kotlin (Kotlin 2.x + JVM 21+)

**Core**: Immutability (`val` + persistent collections), ADTs with `sealed`/`enum class`, `@JvmInline` value classes, never use `!!`

**Errors**: `Result`/`Either`-style (Arrow optional)

**Concurrency**: Structured coroutines (no `GlobalScope`), `withContext(Dispatchers.IO)` for blocking, `Flow` for streams

**Tooling**: detekt + ktlint, KSP over KAPT, JUnit 5 + Kotest + MockK

### Go (Context-First)

**Core**: Context-first APIs (`context.Context`), goroutines/channels with clear ownership, typed/sentinel errors

**Concurrency**: Worker pools with backpressure, `sync` primitives, `errgroup` for structured concurrency

**Tooling**: `golangci-lint` (include `staticcheck`), `gofmt` + `goimports`, race detector

---

## Design & Architectural Guidelines

### Five Required Design Stages (MANDATORY)

**Before ANY code, complete in order:**

1. **ARCHITECT**: System design with component relationships, interfaces/contracts, dependencies
2. **FLOW**: Data pathways, state transitions, sources → transformations → sinks
3. **CONCURRENCY**: Thread interaction, synchronization, happens-before relationships, deadlock avoidance
4. **MEMORY**: Object/resource lifecycle, ownership, lifetimes l(o)=⟨t_alloc,t_free⟩, allocation paths
5. **OPTIMIZE**: Performance strategy, bottlenecks, complexity targets (O/Θ/Ω), budgets (p95/p99)

### Architecture Decision Record (ADR)

- **Status**: [Proposed | Accepted | Deprecated | Superseded]
- **Context**: Problem, constraints, objectives, requirements
- **Decision**: Maximize Σ(Oᵢ × wᵢ) subject to constraints
- **Consequences**: Benefits, trade-offs, risks, impact radius
- **Alternatives**: Options considered and why rejected
- **Verification Plan**: How to measure success/failure, when to revisit

### Core Principles

- **Diagrams are NON-NEGOTIABLE**: Use nomnoml for all architectural/concurrency/memory/flow diagrams
- **Immutability-first**: Explicit public API types, zero-copy/zero-allocation in hot paths
- **Fail-fast**: Typed, contextual errors; strict null-safety; exhaustive pattern matching
- **Safety**: Critical sections, lock ordering, memory ordering/atomics, bounds checks
- **Edge cases**: Input boundaries (empty/null/max/min), error propagation, partial failure, idempotency
- Select patterns pragmatically; avoid dogmatic overengineering
- Document intent, critical sections, lock order, synchronization invariants
