// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package quic

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"testing"
	"testing/synctest"
	"time"
)

// newIdleConnPair returns an established connection pair over in-memory
// sockets. Both sides negotiate a two second idle timeout.
func newIdleConnPair(t *testing.T) (ctx context.Context, serverConn, clientConn *Conn, serverPC *endpointLifecycleSocket) {
	t.Helper()
	ctx = endpointLifecycleContext(t)
	serverConfig, clientConfig := endpointLifecycleTLS(t)
	serverConfig.MaxIdleTimeout = 2 * time.Second
	serverPC = newEndpointLifecycleSocket(ctx, 1234)
	clientPC := newEndpointLifecycleSocket(ctx, 1235)
	serverPC.peer = clientPC
	clientPC.peer = serverPC
	server := openEndpointLifecycle(t, serverPC, serverConfig)
	client := openEndpointLifecycle(t, clientPC, nil)
	clientConn, err := client.Dial(ctx, "udp", server.LocalAddr().String(), clientConfig)
	if err != nil {
		t.Fatal(err)
	}
	serverConn, err = server.Accept(ctx)
	if err != nil {
		t.Fatal(err)
	}
	synctest.Wait()
	return ctx, serverConn, clientConn, serverPC
}

// holdConnLoop blocks c's loop inside a queued func until release is called.
// It returns the idle deadline the loop holds at that moment.
func holdConnLoop(t *testing.T, ctx context.Context, c *Conn) (deadline time.Time, release func()) {
	t.Helper()
	held := make(chan struct{})
	idleDeadline := make(chan time.Time, 1)
	c.sendMsg(func(_ time.Time, c *Conn) {
		idleDeadline <- c.idle.idleTimeout
		<-held
	})
	return endpointLifecycleReceive(t, ctx, idleDeadline), func() { close(held) }
}

// A send must not restart an idle timer that has already expired.
// The loop is held past the deadline with a stream write queued behind it.
func TestConnIdleDeadlinePrecedesQueuedSend(t *testing.T) {
	for _, expired := range []bool{false, true} {
		name := "before deadline"
		if expired {
			name = "at deadline"
		}
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, serverConn, clientConn, _ := newIdleConnPair(t)
				stream, err := serverConn.NewSendOnlyStream(ctx)
				if err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
				time.Sleep(time.Second)

				deadline, release := holdConnLoop(t, ctx, serverConn)
				writeResult := make(chan error, 1)
				serverConn.sendMsg(func(_ time.Time, _ *Conn) {
					_, err := stream.Write([]byte("x"))
					if err == nil {
						err = stream.Flush()
					}
					writeResult <- err
				})
				if expired {
					time.Sleep(time.Until(deadline))
				}
				release()

				if !expired {
					if err := endpointLifecycleReceive(t, ctx, writeResult); err != nil {
						t.Fatal(err)
					}
					if _, err := clientConn.AcceptStream(ctx); err != nil {
						t.Fatalf("stream before idle deadline: %v", err)
					}
					return
				}
				observe, cancel := context.WithDeadline(ctx, deadline.Add(time.Millisecond))
				defer cancel()
				if err := serverConn.Wait(observe); !errors.Is(err, errIdleTimeout) {
					t.Fatalf("Wait after idle deadline = %v, want idle timeout", err)
				}
			})
		})
	}
}

// A packet from the peer that reached the connection before the idle
// deadline restarts the timer, even when the loop handles it late.
func TestConnIdleDeadlineYieldsToQueuedPeerPacket(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, serverConn, clientConn, _ := newIdleConnPair(t)
		deadline, release := holdConnLoop(t, ctx, serverConn)

		stream, err := clientConn.NewSendOnlyStream(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := stream.Write([]byte("x")); err != nil {
			t.Fatal(err)
		}
		if err := stream.Flush(); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		time.Sleep(time.Until(deadline))
		release()

		if _, err := serverConn.AcceptStream(ctx); err != nil {
			t.Fatalf("stream queued before the idle deadline: %v", err)
		}
	})
}

func TestConnIdleDeadlineWakeAheadOfPeerPacket(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, serverConn, clientConn, _ := newIdleConnPair(t)

		outbound, err := serverConn.NewSendOnlyStream(ctx)
		if err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		time.Sleep(time.Second)

		deadline, release := holdConnLoop(t, ctx, serverConn)

		if _, err := outbound.Write([]byte("x")); err != nil {
			t.Fatal(err)
		}
		if err := outbound.Flush(); err != nil {
			t.Fatal(err)
		}

		peerStream, err := clientConn.NewSendOnlyStream(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := peerStream.Write([]byte("peer")); err != nil {
			t.Fatal(err)
		}
		if err := peerStream.Flush(); err != nil {
			t.Fatal(err)
		}

		synctest.Wait()
		time.Sleep(time.Until(deadline) + time.Millisecond)
		release()

		stream, err := serverConn.AcceptStream(ctx)
		if err != nil {
			t.Fatalf("peer packet queued before idle deadline behind wake: %v", err)
		}
		buf := make([]byte, 4)
		if _, err := io.ReadFull(stream, buf); err != nil {
			t.Fatal(err)
		}
		if string(buf) != "peer" {
			t.Fatalf("read %q, want %q", buf, "peer")
		}
	})
}

func TestConnIdleDeadlineLatePeerPacketBehindDroppedPacket(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, serverConn, clientConn, serverPC := newIdleConnPair(t)
		deadline, release := holdConnLoop(t, ctx, serverConn)

		var cid []byte
		for _, id := range serverConn.connIDState.local {
			if serverConn.endpoint.connsMap.byConnID[string(id.cid)] == serverConn {
				cid = id.cid
				break
			}
		}
		if cid == nil {
			t.Fatal("no local conn ID routes to the server conn")
		}
		forged := make([]byte, 1+len(cid)+8)
		forged[0] = 0x40
		copy(forged[1:], cid)
		wrongAddr := net.UDPAddrFromAddrPort(netip.AddrPortFrom(netip.AddrFrom4([4]byte{127, 0, 0, 9}), 9999))
		serverPC.in <- endpointLifecyclePacket{bytes: forged, from: wrongAddr}
		synctest.Wait()
		serverPC.in <- endpointLifecyclePacket{bytes: forged, from: wrongAddr}
		synctest.Wait()

		stream, err := clientConn.NewSendOnlyStream(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := stream.Write([]byte("peer")); err != nil {
			t.Fatal(err)
		}
		if err := stream.Flush(); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()

		time.Sleep(time.Until(deadline) + 100*time.Millisecond)
		release()
		synctest.Wait()

		select {
		case <-serverConn.donec:
		default:
			t.Fatal("server conn revived by a peer packet queued after the idle deadline behind dropped packets")
		}
		if err := serverConn.Wait(ctx); !errors.Is(err, errIdleTimeout) {
			t.Fatalf("Wait after idle deadline = %v, want idle timeout", err)
		}
	})
}
