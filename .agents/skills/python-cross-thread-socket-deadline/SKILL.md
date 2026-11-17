---
name: python-cross-thread-socket-deadline
description: "Use when a Python stdlib HTTP(S) client must be cut off by a deadline from another thread (urllib/http.client, no subprocess)."
---

# Cut off a blocked urllib/http.client request from another thread

Use this when one overall deadline must end stdlib HTTP(S) calls that run in worker threads, and a subprocess or a Future timeout is not allowed. A per-socket timeout alone does not work: a server that trickles one byte per interval resets it forever.

## Procedure

1. Subclass `http.client.HTTPConnection` / `HTTPSConnection`. In `connect()`, call `super().connect()`, then register `self.sock` with a shared, lock-protected tracker. For HTTPS, `self.sock` is the `ssl.SSLSocket` after the handshake; track that one. The raw socket is detached by the wrap (fd -1), so shutting it does nothing.
2. Wire the classes in with `urllib.request.HTTPHandler` / `HTTPSHandler` subclasses whose `http_open` / `https_open` call `self.do_open(<factory>, req)`, and build the opener with `build_opener`.
3. Start a daemon `threading.Timer(time_left, tracker.expire)`; cancel it in `finally`. Measure with `time.monotonic()`.
4. In `expire()`, shut every tracked socket with the **base** method:

   ```python
   socket.socket.shutdown(sock, socket.SHUT_RDWR)
   ```

   NEVER call `sock.shutdown(...)`. `ssl.SSLSocket.shutdown` sets `self._sslobj = None` before the raw shutdown. A concurrent `sendall` then falls back to the raw socket and can send the request, bearer token included, in plaintext; a concurrent reader can raise an uncaught `AttributeError`. `unwrap()` and `close()` clear `_sslobj` too.
5. Catch `OSError` around the shutdown (a closed socket gives `EBADF`).
6. In the worker, catch `OSError`, `http.client.HTTPException`, and `ValueError`. After the shutdown a blocked read gives `BrokenPipeError`, `SSLEOFError`, or an empty read that http.client turns into `RemoteDisconnected` / `IncompleteRead`, depending on Python and OpenSSL version. Check the deadline flag on every error and again after a successful body read, so a truncated body never counts as an answer.

## Limits to disclose

- DNS lookup, TCP connect, the TLS handshake, and a proxy CONNECT tunnel run before `track`, so the deadline does not interrupt them. They end on the socket timeout; `create_connection` gives each resolved address a full timeout.
- Tracking earlier needs the private `_create_connection` attribute.

## Tests that prove it

- Deterministic unit check without TLS: a `socket.socket` subclass that counts calls to its own `shutdown`, built on one end of `socket.socketpair()` (`fileno=left.detach()`). After the cut-off, the count MUST be 0 and the peer `recv(1)` MUST return `b""`. Reverting to `sock.shutdown(...)` makes it fail.
- Behavior check: a loopback server that sends the status line or body one byte per 0.2 s; the call MUST end at the deadline. Cap the trickle (about 25 bytes) so the check fails fast, not after minutes, when the cut-off is broken.
