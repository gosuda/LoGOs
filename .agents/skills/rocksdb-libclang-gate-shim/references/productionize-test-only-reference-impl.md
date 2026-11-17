---
name: productionize-test-only-reference-impl
description: 'Use when productionizing a test-gated Fake*Ctx into a context, driver, or adapter, including a netstack3-core BindingsContext that panics at startup or cannot send traffic. Audit cfg gates and prove reachable behavior. Not for proving regression-test sensitivity. Use prove-test-fix-not-just-green.'
---

# Productionize a test-only reference implementation

A complete reference implementation such as `FakeFooCtx` may depend on helpers behind `#[cfg(any(test, feature = "testutils"))]`.
Mirror its structure after auditing those gates in one pass.
This replaces one-error-at-a-time discovery with a known worklist.

## Procedure

1. Before writing any impl, put a const assertion at the bottom of the assembly module.
   ```rust
   const fn assert_bindings_context<BC: TheLib::BindingsContext>() {}
   const _: () = assert_bindings_context::<MyCtx>();
   ```
   A missing bound gets a named error instead of an inference cascade at the first call site.
   An upstream requirement change also fails this assertion.
2. Read the reference implementation's whole impl block.
   Record every `impl ... for FakeCtx` with its line number as the acceptance checklist.
   Skip only test-harness traits such as `WithFakeTimerContext`, `WithFakeFrameContext`, and `#[cfg(loom)]` blocks.
3. Read its `use` statements.
   Flag imports from `testutil` or `testutils` modules for the gating audit.
4. Before copying code, locate every helper type's definition.
   Inspect `#[cfg]` attributes on both the item and its enclosing module.
   ```bash
   grep -rn "pub struct RingBuffer" -B 12 <crate>/src/
   grep -rn "mod testutil" <crate>/src/
   ```
   A type can lack an attribute while its enclosing `testutil` module is gated far above it.
5. Classify every gated item using the rules below.
   Implement each checklist item with the corresponding production replacement.
6. When a method disappears while its siblings resolve, inspect its definition before bisecting trait bounds.
   A bare `no method named X found` without an unsatisfied-bound list is the convenience-method gating symptom.
7. Document blocked export gaps by method, inaccessible parameter type, and the one-line upstream fix.
   Do not disguise the missing capability or enable `testutils` to reach it.
8. Probe uncertain API shapes by calling the real API from a throwaway `#[test]` that prints its result.
   Run the probe, then delete it.
   A probe answers a one-time question. A contract that has broken once gets a persisted test.
9. Exercise reachable behavior through timers or another path that avoids the blocked capability.
   Observe the clock, dispatch, and emitted output rather than claiming compilation proves runtime behavior.

## Rules

- Reimplement gated data structures such as ring buffers and monotonic identifier allocators by mirroring the upstream algorithm.
  Do not invent a replacement algorithm.
- Replace fake policies using `unimplemented!()`, `panic!`, `Never`, `Infallible`, or no-ops with real behavior.
  Deliver events into a queue the caller can drain. These stubs otherwise fail when production input reaches them.
- Supply explicit values where a `Default` implementation is test-gated.
  Comment where the chosen numbers come from because the library supplies no production default.
- Enumerate concrete types instead of adding a competing blanket implementation for a test-gated marker trait.
  Never duplicate `impl<T> ForeignTrait<T> for O`: feature unification can enable both implementations and break coherence.
- Never enable a production dependency's `testutils` feature to obtain gated helpers.
  Feature unification is per invocation and leaks test scaffolding across the build, potentially introducing upstream blanket-impl conflicts.
- Select tests that do not cross an export gap.
  A public method with an unexported parameter type cannot be called when no value of that type can be constructed.

## Traps

- Auto traits: `PhantomData<D>` inherits `D`'s auto traits.
  Use `PhantomData<fn() -> D>` when the containing trait requires `Send` for every `D`.
- Recursive bounds: deeply nested context traits can exceed the recursion limit while proving socket-state `Send` or `Sync`.
  Add `#![recursion_limit = "256"]` with a comment naming that cause.
- Borrowed slices: a borrow cannot escape a `MutexGuard`.
  For `peek_with(&'a mut self, f: F) where F: FnOnce(Payload<'a>)`, own the backing ring inline, not behind `Arc<Mutex<_>>`.
  Keep a separate `Arc<Mutex<VecDeque<u8>>>` staging queue for application writes.
  Refill the owned ring at the start of each peek.

## Netstack3 reference checklist

- Mirror `FakeBindingsCtx`, the complete in-tree `netstack3-core` reference behind the testutils gate.
  Specialize the const assertion to `netstack3_core::BindingsContext` and `HostBindingsCtx` before the type compiles.
  This exposes missing bounds without a deep `CoreApi` inference failure.
- Audit the netstack3 surface before copying the reference implementation:
  ```bash
  grep -rn 'cfg(any(test, feature = "testutils"))' -A 3 crates/netstack3-*/src/ | grep -B1 -A3 '<TYPE YOU WANT>'
  ```
  Classify every hit as requiring a production replacement, rather than enabling `netstack3-*/testutils`.
- Replace the gated helpers using this checklist:

| Wanted | Reality | Replacement |
|---|---|---|
| `DeviceApi::add_device_with_default_state` | test-only | `add_device(bindings_id, props, metric, external_state, tx_allocator)` |
| `netstack3_tcp::testutil::RingBuffer` | test-only | own ring mirroring the upstream algorithm |
| `AlwaysDefaultsSettingsContext` | test-only | `impl SettingsContext<T>` per concrete settings type |
| `TcpSettings: Default` | test-only | explicit buffer-size policy |
| `MonotonicIdentifier` | test-only | own `DeviceIdentifier` with `Display` + `DeviceIdAndNameMatcher` |
| `NoOpSocketOpsFilter` | test-only | own `SocketOpsFilter` returning `Pass`/`Accept` |
| `impl DeviceClassMatcher<()> for ()` | test-only | own unit device-state type because `()` is foreign |

- Implement `SettingsContext<T>` for `UdpSettings`, `TcpSettings`, and `IcmpEchoSettings` concretely.
  Only `UdpSettings` and `IcmpEchoSettings` have a real `Default`.
  Never add `impl<T: Default + 'static> SettingsContext<T> for HostBindingsCtx`: it overlaps the upstream testutils blanket impl under feature unification.
- Return an owned, cloneable `Arc<Mutex<StdRng>>` newtype from `RngContext::Rng<'a>`.
  The RNG lives behind the context mutex, so a borrowed handle cannot escape its guard.
- Keep `SendBuffer::peek_with`'s ring inline and refill it from the shared staging queue on each peek.
  `ReceiveBuffer` behind a lock is fine because it copies input.
- Apply the phantom-data rule to `LinkResolutionNotifier<D>`, which requires `Send` for every `D`.
- Match only Ethernet and PureIp when draining `tx_available`.
  Loopback and blackhole queues are undrivable because their `DequeueContext` is `Never`.

## Netstack3 runtime proof

1. Seed the SLAAC secret from the bindings RNG in the constructor, before any caller customization.
   `StackStateBuilder::default()` followed by `build_with_ctx` otherwise panics with `stable SLAAC secret key was not provided to Ipv6StateBuilder`.
   ```rust
   let secret = IidSecret::new_random(&mut bindings_ctx.rng());
   let _ = builder.ipv6_builder().slaac_stable_secret_key(secret);
   ```
2. Use a real-API probe when documentation cannot settle the API shape.
   Adapt this example to the uncertain call:
   ```rust
   #[test]
   fn probe() {
       let mut stack = /* build */;
       let n = stack.api().routes::<Ipv4>().fold_routes(0usize, |a, _t, e| { println!("{e:?}"); a + 1 });
       println!("ROUTES={n}");
       println!("SEND={:?}", /* the call you are unsure about */);
   }
   ```
3. Treat route-lookup tests as blocked because routes cannot be installed from outside netstack3-ip.
   Use router solicitation instead: it schedules a real core timer that emits a frame without consulting the route table.
   ```rust
   Ipv6DeviceConfigurationUpdate {
       max_router_solicitations: Some(NonZeroU8::new(2)),
       ip_config: IpDeviceConfigurationUpdate {
           ip_enabled: Some(true), gmp_enabled: Some(true), ..Default::default()
       },
       ..Default::default()
   }
   ```
4. Fire the scheduled timer and observe frame egress to prove the clock, timer heap, and dispatch end to end.
5. Drain a second stack's own egress before feeding it the emitted frame.
   Observe ingress through a device socket with `Protocol::All`.
   Device sockets see egress too, so the receiver's own solicitation would otherwise be counted as received input.

## Verify

The const assertion compiles and every non-harness checklist implementation exists without enabling testutils.
The selected runtime path demonstrates emitted output, with blocked export-dependent capabilities named separately.
For netstack3, the router-solicitation proof observes timer-driven egress and second-stack ingress without counting the receiver's own egress.
