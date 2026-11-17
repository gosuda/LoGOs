---
name: prove-cancellation-guard-and-its-wiring
description: 'Use when proving an RAII cancellation guard and its callsite wiring for an async spawn-before-return factory. Run three behavior tests plus the wiring mutation that usually survives, because Drop tests pass without an abort. Not for regression tests that must fail against a reverted fix. Use prove-test-fix-not-just-green.'
---

# Prove a cancellation guard and its wiring

A function that spawns tasks before returning leaks them when its caller is cancelled. The caller drops its own handle while the spawned tasks hold their own clones, and nothing reachable can stop them. An RAII guard fixes it, and two mutations decide whether the fix is real.

## Procedure

1. Own the resource in an `Option`, consume `self` in the operation, and disarm last:
   ```rust
   struct Connecting(Option<Arc<Client>>);

   impl Connecting {
       const fn new(client: Arc<Client>) -> Self { Self(Some(client)) }

       // Injectable seam: a test can occupy the in-flight window
       // without the real dependency.
       async fn connect_with<F, Fut>(mut self, connect: F) -> Result<Arc<Client>, Error>
       where F: FnOnce(Arc<Client>) -> Fut, Fut: Future<Output = Result<(), Error>> {
           let Some(client) = self.0.clone() else { return Err(/* already released */) };
           connect(Arc::clone(&client)).await?;   // error, panic, or drop leaves it armed
           self.0 = None;                         // disarm only now
           Ok(client)
       }

       async fn connect(self) -> Result<Arc<Client>, Error> {
           self.connect_with(|c| async move { c.connect().await }).await
       }
   }

   impl Drop for Connecting {
       fn drop(&mut self) {
           if let Some(c) = self.0.take() { c.cancel_tasks_now(); }
       }
   }
   ```
2. Put the guard in the shared factory rather than one callsite: every caller inherits it.
3. `Drop` never awaits and never blocks on a lock: cancel the parent token, reach any inner token with `try_lock`, and log contention. Spawned tasks all select on the parent, so the parent is sufficient.
4. Keep no parallel `connected: bool`: the `Option` is the single source of truth.
5. Never test through the guard's private field: `guard.0.take()` reproduces the implementation, so drive `connect_with`.

## Three behavior tests

1. In-flight cancellation: inject a connect that signals a `oneshot` then `pending()`. `Box::pin` the future, poll it once to `Pending`, await the rendezvous, assert not yet cancelled, drop it, assert cancelled.
2. Success releases: inject `async { Ok(()) }`, assert the same `Arc` comes back with `Arc::ptr_eq`, and assert nothing was cancelled.
3. Failure cancels: inject `async { Err(..) }`, assert the typed error and the cancellation.
4. If the resource lacks `Debug`, `.expect()` will not compile: use `let Ok(x) = .. else { panic!(..) };`.

## Two mutations

| Mutation | Expect |
|---|---|
| move `self.0 = None` before the await | in-flight and failure tests fail |
| replace the factory body with the unguarded form | often survives |

## When the wiring mutation survives

1. Run the second mutation anyway. If it survives, nothing behavioral binds the factory to the guard, which could be deleted with every test staying green.
2. Make the raw constructor private so the guarded factory is the only way to obtain the resource. Check first for legitimate callers needing construct-then-configure-then-connect: if one exists, this option is unavailable and the report must say why.
3. Build the loopback fixture (server handshake plus auth stub) and test the factory directly.
4. Accept it as a named residual: the bypass makes the guard's method dead code, so the build warns. Record the survivor in the ledger and the report, and do not describe the unit as closed.

## Drop-test trap

1. A test asserting only token cancellation passes with `handle.abort()` deleted: the cancel alone satisfies it.
2. Make the spawned task ignore its token:
   ```rust
   let dropped = Arc::new(AtomicBool::new(false));
   let guard = DropGuard(Arc::clone(&dropped));   // sets the flag in its own Drop
   let (started_tx, started_rx) = oneshot::channel();
   let handle = tokio::spawn(async move {
       let _guard = guard;               // moved in first
       let _ = started_tx.send(());      // proven polled before we drop anything
       std::future::pending::<()>().await // only an abort can end this
   });
   started_rx.await.expect("task started");
   ```
3. Wait for the witness under `tokio::time::timeout`, never a bare `yield_now()`, which makes the test scheduler-timed rather than causal.
4. Mutation-prove it: keep the `cancel()` calls, delete the `abort()` calls, and confirm exactly these tests fail.

## Verify

Every mutated file is restored byte-identically against a pre-mutation copy with `sha256sum`, and the report states mutations run, killed, and survived separately. A survivor is precisely the fact a reader needs: `N mutation proofs, each killing its test` is false the moment one survives.
