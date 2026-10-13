package netfault

import (
	"context"
	"io"
	"net"
	"testing"
	"time"
)

func echoServer(t *testing.T) string {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { io.Copy(c, c); c.Close() }()
		}
	}()
	return ln.Addr().String()
}

func roundTrip(t *testing.T, c net.Conn) time.Duration {
	t.Helper()
	start := time.Now()
	if _, err := c.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4)
	if _, err := io.ReadFull(c, buf); err != nil {
		t.Fatal(err)
	}
	return time.Since(start)
}

func TestLatency(t *testing.T) {
	addr := echoServer(t)
	l := NewLink()
	c, err := l.Dial(context.Background(), "tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if d := roundTrip(t, c); d > 50*time.Millisecond {
		t.Fatalf("healthy round trip took %s", d)
	}
	l.Update(func(c *Conditions) { c.Latency = 200 * time.Millisecond })
	if d := roundTrip(t, c); d < 190*time.Millisecond {
		t.Fatalf("latency not applied: %s", d)
	}
}

func TestDownRefusesDialAndClosesConns(t *testing.T) {
	addr := echoServer(t)
	l := NewLink()
	c, err := l.Dial(context.Background(), "tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	l.Update(func(c *Conditions) { c.Down = true })
	if _, err := c.Write([]byte("x")); err == nil {
		if _, err := c.Read(make([]byte, 1)); err == nil {
			t.Fatal("connection still usable while link is down")
		}
	}
	if _, err := l.Dial(context.Background(), "tcp", addr); err == nil {
		t.Fatal("dial succeeded while link is down")
	}
	l.Set(Conditions{})
	if _, err := l.Dial(context.Background(), "tcp", addr); err != nil {
		t.Fatalf("dial after restore: %v", err)
	}
}

func TestBlackholeStallsUntilDeadline(t *testing.T) {
	addr := echoServer(t)
	l := NewLink()
	c, err := l.Dial(context.Background(), "tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	l.Update(func(c *Conditions) { c.Blackhole = true })
	c.SetWriteDeadline(time.Now().Add(100 * time.Millisecond))
	_, err = c.Write([]byte("x"))
	ne, ok := err.(net.Error)
	if !ok || !ne.Timeout() {
		t.Fatalf("expected timeout, got %v", err)
	}
	// Traffic flows again once the blackhole is lifted.
	c.SetWriteDeadline(time.Time{})
	l.Set(Conditions{})
	roundTrip(t, c)
}

func TestDNSFailure(t *testing.T) {
	l := NewLink()
	l.Set(Conditions{DNSFailure: true})
	_, err := l.Dial(context.Background(), "tcp", "cpms.example:443")
	if _, ok := err.(*net.DNSError); !ok {
		t.Fatalf("expected DNS error, got %v", err)
	}
}

// Closing a connection while the link is silently down must not leave a
// reader blocked, and the CPMS side must not see the close.
func TestSilentCloseUnblocksReaderAndKeepsPeerOpen(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	peerClosed := make(chan struct{})
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		c.Read(make([]byte, 1)) // returns only when the client side really closes
		close(peerClosed)
	}()
	l := NewLink()
	c, err := l.Dial(context.Background(), "tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	readErr := make(chan error, 1)
	go func() {
		_, err := c.Read(make([]byte, 1))
		readErr <- err
	}()
	time.Sleep(50 * time.Millisecond)
	l.Set(Conditions{Down: true, Silent: true})
	c.Close()
	select {
	case <-readErr:
	case <-time.After(time.Second):
		t.Fatal("reader still blocked after Close")
	}
	select {
	case <-peerClosed:
		t.Fatal("peer noticed the close during a silent outage")
	case <-time.After(200 * time.Millisecond):
	}
	l.Close()
	select {
	case <-peerClosed:
	case <-time.After(time.Second):
		t.Fatal("zombie socket not released by Link.Close")
	}
}
