# Compile-Time Reflection Metadata & Automatic Reflection Binary Optimization

Normative specification addendum for virtual `package "comptime"` type metadata
and relational intrinsics, `const if` type-kind predicates, `logos.toml`
`[build] reflect_opt`, `logos lint` (`perf::static_reflect`), and `logos next`
(`reflect-comptime`), extending `SPEC.md` Section 1.2 (`RFC-102`, compiler
linter), Section 1.3 (`RFC-103`, `logos next`), Section 2.5 (`RFC-205` /
`T-205`, virtual `package "comptime"`), Section 6 (`logos eject`), Section 8.3
(`logos.toml` `[build]` table), and `IMPLEMENTATION.md` Table T (`T-205`).

## 1. Virtual `package "comptime"` Extensions (`T-205`)

### 1.1 Type Metadata & Relational Constant Intrinsics

In `.lgo` files importing `"comptime"`, the following zero-argument generic
functions evaluate at compile time to untyped Go constants equal to the
corresponding `reflect` queries over the lowered Go runtime type `G`
(`reflect.TypeFor[G]()`) without retaining runtime `reflect` descriptors or
linking `package reflect`:

| Intrinsic | Constant Kind | Normative Semantics & Diagnostics |
| --- | --- | --- |
| `comptime.TypeName[T]()` | untyped `string` | Equal to `reflect.TypeFor[G]().Name()` (`""` for unnamed composite types; unqualified identifier or instantiated link name for defined types and boxed `logos/rt.Option[T]`). Fails with `[comptime::unspellable_type]` when the runtime name cannot be determined statically. |
| `comptime.TypeString[T]()` | untyped `string` | Equal to `reflect.TypeFor[G]().String()` (package-name qualified at top level, full import-path qualified inside generic type arguments). Fails with `[comptime::unspellable_type]` when the runtime display string cannot be determined statically. |
| `comptime.PkgPath[T]()` | untyped `string` | Equal to `reflect.TypeFor[G]().PkgPath()` (defining package import path for defined types, `"unsafe"` for `unsafe.Pointer`, `"logos/rt"` for boxed options, `""` for predeclared and unnamed composite types). |
| `comptime.KindString[T]()` | untyped `string` | Equal to `reflect.TypeFor[G]().Kind().String()` (`"ptr"` for pointers and bare pointer options, `"struct"` for structs, tuples, and boxed options, `"uint8"` for `byte`, `"int32"` for `rune`, `"unsafe.Pointer"` for `unsafe.Pointer`, etc.). Fails with `[comptime::unspellable_type]` on non-method-set constraint interfaces. |
| `comptime.Comparable[T]()` | untyped `bool` | Equal to `reflect.TypeFor[G]().Comparable()` across basic, pointer, channel, interface, array, struct, option, and tuple types. |
| `comptime.NumField[T]()` | untyped `int` | Equal to `reflect.TypeFor[G]().NumField()` when `T` (peeling transparent `const` / read-only views) has a struct or tuple underlying type; fails with `[comptime::not_struct]` otherwise. |
| `comptime.Bits[T]()` | untyped `int` | Equal to `reflect.TypeFor[G]().Bits()` on target numeric basic types (`int*`, `uint*`, `uintptr`, `float32`, `float64`, `complex64`, `complex128`); fails with `[comptime::not_numeric]` otherwise. |
| `comptime.Implements[T, I]()` | untyped `bool` | Equal to `reflect.TypeFor[G_T]().Implements(reflect.TypeFor[G_I]())`; fails with `[comptime::not_interface]` when `I` is not a method-set interface, or `[comptime::unspellable_type]` when `T` embeds a non-method-set constraint interface. |
| `comptime.AssignableTo[T, U]()` | untyped `bool` | Equal to `reflect.TypeFor[G_T]().AssignableTo(reflect.TypeFor[G_U]())` (channel direction assignability, struct tag identity, and interface implementation); fails with `[comptime::unspellable_type]` on non-method-set constraint interfaces. |
| `comptime.ConvertibleTo[T, U]()` | untyped `bool` | Equal to `reflect.TypeFor[G_T]().ConvertibleTo(reflect.TypeFor[G_U]())` (numeric/string/slice/array conversions, tag-ignoring struct/pointer conversions, and interface implementation); fails with `[comptime::unspellable_type]` when runtime descriptor identity cannot be decided statically. |

**Normative type-representation and specialization rules (`[T-205]`)**:
- **Postfix option type arguments (`T?`)**: Every 1-type-argument and
  2-type-argument `comptime` generic call and type form (`TypeName`,
  `TypeString`, `PkgPath`, `KindString`, `Comparable`, `NumField`, `Bits`,
  `Implements`, `AssignableTo`, `ConvertibleTo`, `SizeOf`, `AlignOf`,
  `HasPointers`, `HasUnexported`, `Len`, `Elem`, `IsStruct`, `IsArray`,
  `IsInterface`, `IsPointer`, `IsSlice`, `IsMap`, `IsChan`, `IsFunc`, `IsBasic`,
  `TypeOf`, and `Fields`) resolves postfix LoGOs option syntax (`T?`) via
  `syntax.LogosTypeArguments` before unpacking type arguments. Bare options
  (`*U?`) lower to their pointer payload, whereas boxed options (`int?`) lower
  to `logos/rt.Option[T]`.
- **Relational runtime-descriptor normalization**: `Implements`, `AssignableTo`,
  and `ConvertibleTo` equate boxed `T?` options with `logos/rt.Option[T]`,
  equate structurally identical unnamed non-empty interface literals (matching
  deduplicated runtime `*abi.Type` descriptors), and model `reflect`
  tag-ignoring conversions across distinct block-scoped defined types sharing
  runtime name, kind, package path, and underlying representation—while keeping
  instantiated generic and boxed-option descriptors distinct because their
  runtime names embed `Vargen`-qualified link strings. Comptime-generic receiver
  method templates (`ir.Nointerface` in native builds and retired to plain
  functions in `logos eject`) are excluded from runtime method sets.
- **Unspellable runtime names**: When a type's runtime name or display string
  depends on compiler-assigned local `Vargen` numbering or non-runtime syntax
  (e.g., generic type arguments containing function-local defined types,
  unexported struct/embedded fields, non-empty interface literals inside generic
  instantiations, non-method-set constraint interfaces, or type parameters
  inside non-comptime runtime-stenciled generic functions/methods), compilation
  fails with `[comptime::unspellable_type]`.
- **Evaluation positions and `logos eject`**: Concrete type arguments fold
  eagerly in any expression or `const` initializer. Dependent type arguments
  (`T`, `f.Type`) defer inside comptime generic functions/methods (recording
  `constant.Unknown` during generic declaration checks so division/shift checks
  run per specialization while preserving exact pre-conversion `constant.Int`
  values across float/complex contextual conversions), `const if` conditions,
  and `const for` bodies. During `logos eject`, every metadata and relational
  intrinsic lowers to a plain Go constant literal so zero `comptime.*`
  references remain in ejected Go source.

### 1.2 `const if` Type-Kind Predicates

In `const if` condition expressions, virtual `package "comptime"` provides nine
compile-time-only type-kind predicates over the lowered underlying type (peeling
transparent `const` / read-only wrappers and bare pointer options while treating
boxed `logos/rt.Option[T]` options as structs):

- `comptime.IsStruct[T]() bool`: struct, tuple, or boxed option underlying type.
- `comptime.IsArray[T]() bool`: fixed-length array underlying type (`[N]U`).
- `comptime.IsInterface[T]() bool`: interface underlying type.
- `comptime.IsPointer[T]() bool`: pointer underlying type (`*U`, including bare `*U?`).
- `comptime.IsSlice[T]() bool`: slice underlying type (`[]U`).
- `comptime.IsMap[T]() bool`: map underlying type (`map[K]V`).
- `comptime.IsChan[T]() bool`: channel underlying type (`chan U`, `<-chan U`, `chan<- U`).
- `comptime.IsFunc[T]() bool`: function signature underlying type (`func(...) ...`).
- `comptime.IsBasic[T]() bool`: predeclared basic scalar, `string`, or `unsafe.Pointer` underlying type.

Each predicate folds to an untyped boolean constant for concrete `T` and defers
per instantiation or per field for dependent comptime arguments. Any use outside
a `const if` condition fails with `[comptime::runtime_use]`.

## 2. Automatic Reflection Optimization (`[build] reflect_opt`)

### 2.1 Configuration, Activation Tiers & Provenance

`logos.toml` accepts an optional boolean key `reflect_opt` in `[build]`:

```toml
[build]
reflect_opt = true # optional; defaults to true at O2, O3, and Os
```

- **Default (`reflect_opt` omitted)**: Enabled automatically under the `logos`
  driver at `-O=2` (default `logos` tier), `-O=3`, and `-O=s`; disabled at
  `-O=1`, `-O=0`, and for all invocations of the plain `go` driver.
- **Explicit opt-in (`reflect_opt = true`)**: Enables optimization at `-O=1`,
  `-O=2`, `-O=3`, and `-O=s` under `logos` (remains disabled at `-O=0` for
  debugging fidelity and under plain `go`).
- **Explicit opt-out (`reflect_opt = false`)**: Disables compiler and linker
  reflection optimization across all optimization tiers.
- **Provenance & toolchain flags**: When active, `cmd/go` passes
  `-d=logosreflectopt=1` to `cmd/compile` (`>0` enables, `<=0` disables) on
  first-party / main-module packages only (keeping `std` cache-shared and
  third-party dependencies auditable under `[capabilities] transitive_reflect`),
  and passes `-logos.reflectopt` to `cmd/link` for static binary builds.

### 2.2 Transparent IR Reflection Lowering (`cmd/compile`)

- **Static `reflect.Type` & composite constructors (`walk/reflectopt_logos.go`)**:
  - Resolves `reflect.TypeFor[T]()`, `reflect.TypeOf(concrete)`, `Value.Type()`,
    `Elem`, `Key`, `In(constIdx)`, `Out(constIdx)`, and static composite
    constructors (`PointerTo`, `PtrTo`, `SliceOf`, `ArrayOf(constCount, elem)`
    bounded by `count >= 0` and `elem.Size()*count < types.MaxWidth`, `MapOf`
    with comparable keys, and `ChanOf` with `elem.Size() < 1<<16`).
  - Folds `Kind`, `ChanDir`, `Size`, `Align`, `FieldAlign`, `Bits`, `Name`,
    `String`, `PkgPath`, `Comparable`, `NumField`, `NumIn`, `NumOut`,
    `IsVariadic`, `NumMethod`, `Implements`, `AssignableTo`, `ConvertibleTo`,
    `OverflowInt`, `OverflowUint`, `OverflowFloat`, and `Type` `==`/`!=`
    comparisons while retaining receiver/argument side effects and statement /
    `go` / `defer` call frames.
- **`StructField` & `StructTag` folding**:
  - Resolves `Type.Field(constIdx)`, `Type.FieldByIndex(constIntSlice)`, and
    `Type.FieldByName(constName)` (exact BFS embedding search with same-depth
    ambiguity annihilation), tracking single-assignment `PAUTO` and `AutoTemp`
    `Type`, `Value`, `StructField`, and `StructTag` locals (excluding `*ir.Decl`
    nodes from dead-local read counts).
  - Folds `StructField` selectors (`Name`, `PkgPath`, `Tag`, `Type`, `Offset`,
    `Anonymous`), `IsExported()`, `len(f.Index)`, `StructTag.Get(constKey)`, and
    2-value `f, ok := t.FieldByName(...)` / `val, ok := tag.Lookup(...)`
    assignments (evaluating LHS place expressions before RHS side effects).
    Constant element indexing `f.Index[constIdx]` folds only on unaliased fresh
    descriptor results so slice alias writes (`s := f.Index; s[0] = ...`) and
    address-taking (`&f.Index[0]`) retain exact runtime semantics.
- **Settable fixed-address `reflect.Value` lowering & call-boundary snapshots**:
  - Tracks provably non-nil `reflect.ValueOf(&x).Elem()` and
    `reflect.Indirect(reflect.ValueOf(&x))` chains (including post-inlining
    `InlinedCallExpr` `reflect.ValueOf` and exported value-struct
    `.Field(constIdx)` / `.FieldByName(constName)` projections), requiring exact
    pointee type identity so representation-preserving pointer casts
    (`(*Other)(&x)`) never alias or suppress runtime type-assertion panics.
  - Folds `CanAddr`/`CanSet` accurately, lowers `SetBool`, `SetInt`, `SetUint`,
    `SetFloat`, `SetComplex`, `SetString`, `SetZero`, and `Set` before escape
    analysis to direct native assignments (keeping mutated locals on the stack),
    folds `Addr().Interface().(*T)`, `reflect.New`/`Zero`/`ValueOf(x).Interface().(T)`
    (preserving defined-pointer type assertion panics), and value-comparable
    blank-free `reflect.DeepEqual(a, b) -> a == b`, and snapshots folded `Value`
    getters, `Interface()`, and `DeepEqual` into `AutoTemp` locals so sibling
    call-argument mutations observe pre-call values.
- **Indexed method narrowing**: Pre-walk analysis resolves
  `Value.Method(constIdx)` and `Type.Method(constIdx)` on statically known
  receivers to targeted `R_USENAMEDMETHOD` relocations instead of setting global
  `AttrReflectMethod`.

### 2.3 Linker Reflection & Synthetic Symbol Deadcode (`cmd/link`)

When `-logos.reflectopt` is active on static single-binary links
(`cmd/link/internal/ld/reflectopt_logos.go`):

1. **Demand-driven `R_METHODOFF` & synthetic symbol deferral**: Defers
   `R_METHODOFF` method-signature retention unless a method-signature inspector
   (`reflect.(*rtype).Method`, `MethodByName`, `Value.Method`, etc.) becomes
   reachable, and defers synthetic `.args_stackmap`, `.stkobj`, and `go:func.*`
   relocations until their owning text symbols become reachable.
2. **Two-tier `ChildIface` (`UsedInIface`) propagation**:
   - *Tier 1 (pointer-element only)*: Activated when `internal/reflectlite`
     interface assignment/boxing helpers (`Value.assignTo`, `valueInterface`,
     `packEface`, `ifaceE2I`, as used by `errors.As`) become reachable; marks
     `UsedInIface` only across `abi.Pointer` parent-to-element edges, pruning
     dead exported methods on nested struct/slice/map/func children in
     `errors`/`sort`/`context` binaries.
   - *Tier 2 (full composite children)*: Activated only when `package reflect`
     interface-boxing or method-invocation helpers become reachable.
3. **Static `.typelink` table pruning**: Omits `.typelink` entries when no
   runtime typelink consumer (`PointerTo`, `SliceOf`, `MapOf`, `ChanOf`,
   `FuncOf`, `ArrayOf`, `StructOf`, `reflect.typelinks`) remains reachable.

## 3. Source Migration & Linting (`logos lint` & `logos next`)

- **`perf::static_reflect` (`logos lint`)**: `LintOnly` warning rule on `.lgo`
  packages reporting static `reflect.TypeFor[T]()`, `reflect.TypeOf(pureExpr)`,
  `reflect.ValueOf(pureExpr).Type()`, and chained `.Elem()`, `.Key()`,
  `PointerTo`, `PtrTo`, and `SliceOf` queries (covering `.Name()`, `.String()`,
  `.PkgPath()`, `.Kind().String()`, `.Comparable()`, `.NumField()`, `.Bits()`,
  `.Size()`, `.Align()`, `.FieldAlign()`, `.Len()`, `.Implements(u)`,
  `.AssignableTo(u)`, and `.ConvertibleTo(u)`) replaceable by `comptime.*`, with
  atomic single-diagnostic import autofixes.
- **`reflect-comptime` (`logos next`)**: Batch `.go -> .lgo` migration rule
  rewriting eligible static `reflect` queries to `comptime.*` (swapping or
  removing unused `"reflect"` import declarations across single or multi-alias
  imports) and emitting deduplicated `ai-patch` tasks when dynamic or
  non-rewritable `reflect` calls remain.
- **Compile-clean rewrite invariants (shared by `logos lint` and `logos next`)**:
  - *Type spelling & foreign visibility*: Spells basic types, pointers, slices,
    arrays, maps, directional channels (`chan (<-chan T)`), non-generic function
    signatures, empty/unnamed method-set interfaces, instantiated generics, and
    `unsafe.Pointer`. Declines derived or expression types referencing
    unexported foreign named types or unnamed interfaces with unexported foreign
    methods (falling back to accessible exported type aliases when available).
  - *Whole-file import & local liveness*: Tracks exact net package-reference
    deltas across every imported `*types2.PkgName` so `"reflect"` is retained
    whenever rewritten type arguments still reference `reflect.*` types, and
    derived-type or expression-discarding rewrites that would strand any
    non-removable import or block-local variable are declined.
  - *Semantic & target-independence guards*: Preserves `int(...)` and
    `uintptr(...)` result types, statement-context `_ = ...` assignments, `go` /
    `defer` call frames, and package-level variable initialization order;
    rejects non-empty interface-keyed or side-effecting composite literals,
    constant-sensitive expression positions (expression `switch` case/arm
    clauses, map literal keys, indexed or sliced string receivers, array or
    pointer-to-array `len`/`cap`/`range` operands, `make` size/capacity
    arguments, and closed-union comparisons), wrapping arithmetic / shift
    contexts where constant promotion
    alters semantics, target-dependent layout queries (`Size`, `Align`, `FieldAlign`,
    `Len`, and `int`/`uint`/`uintptr` `Bits`) outside generic/comptime layout
    positions, and non-comptime generic-receiver methods.
