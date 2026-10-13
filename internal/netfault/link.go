// Package netfault injects network faults between a virtual charger and the
// CPMS. Every charger owns a Link; the Link dials TCP connections and wraps
// them so that latency, jitter, packet loss, bandwidth limits, blackholes,
// outages, DNS/TLS failures and TCP resets can be switched on and off at
// runtime.
package netfault

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"os"
	"sync"
	"time"
)

// Conditions describes the network as seen by one charger.
type Conditions struct {
	// Down means the uplink is gone: new dials fail. With Silent=false open
	// connections are closed immediately (the peer sees a FIN). With
	// Silent=true they stall like a half-open TCP connection: the CPMS keeps
	// believing the charger is connected until it next sends data after the
	// network comes back.
	Down   bool `json:"down"`
	Silent bool `json:"silent"`
	// Blackhole stalls all traffic (and new dials) without closing anything.
	Blackhole bool `json:"blackhole"`
	// Latency is added to the round trip time (half per direction).
	Latency time.Duration `json:"latency"`
	// Jitter adds a uniformly distributed extra delay of up to Jitter.
	Jitter time.Duration `json:"jitter"`
	// Loss is the packet loss ratio (0..1). TCP hides loss behind
	// retransmissions, so it is modelled as retransmission timeouts.
	Loss float64 `json:"loss"`
	// BandwidthKbps limits throughput in both directions (0 = unlimited).
	BandwidthKbps int  `json:"bandwidth_kbps"`
	DNSFailure    bool `json:"dns_failure"`
	TLSFailure    bool `json:"tls_failure"`
}

// Healthy reports whether no fault is active.
func (c Conditions) Healthy() bool { return c == Conditions{} }

func (c Conditions) stalled() bool { return c.Blackhole || (c.Down && c.Silent) }

// Link is the network path of one charger.
type Link struct {
	mu      sync.Mutex
	cond    Conditions
	changed chan struct{} // closed and replaced on every change
	conns   map[*faultConn]struct{}
	zombies map[*zombie]struct{}
	dialer  net.Dialer
}

// NewLink returns a healthy link.
func NewLink() *Link {
	return &Link{
		changed: make(chan struct{}),
		conns:   map[*faultConn]struct{}{},
		zombies: map[*zombie]struct{}{},
	}
}

// Conditions returns the current conditions.
func (l *Link) Conditions() Conditions {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.cond
}

func (l *Link) snapshot() (Conditions, <-chan struct{}) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.cond, l.changed
}

// Set replaces the conditions.
func (l *Link) Set(c Conditions) { l.Update(func(cur *Conditions) { *cur = c }) }

// Update modifies the conditions atomically.
func (l *Link) Update(fn func(*Conditions)) {
	l.mu.Lock()
	prev := l.cond
	fn(&l.cond)
	next := l.cond
	close(l.changed)
	l.changed = make(chan struct{})

	var abort []*faultConn
	if next.Down && !next.Silent && !(prev.Down && !prev.Silent) {
		for fc := range l.conns {
			abort = append(abort, fc)
		}
	}
	var reset []*zombie
	if !next.Down && !next.Blackhole {
		for z := range l.zombies {
			if z.gotData() {
				reset = append(reset, z)
			}
		}
	}
	l.mu.Unlock()

	for _, fc := range abort {
		fc.abort()
	}
	for _, z := range reset {
		z.reset()
	}
}

// Reset aborts all open connections with a TCP RST, as a NAT timeout or a
// middlebox would.
func (l *Link) Reset() {
	l.mu.Lock()
	conns := make([]*faultConn, 0, len(l.conns))
	for fc := range l.conns {
		conns = append(conns, fc)
	}
	l.mu.Unlock()
	for _, fc := range conns {
		fc.abort()
	}
}

// Close releases every connection, including half-open ones.
func (l *Link) Close() {
	l.Set(Conditions{})
	l.Reset()
	l.mu.Lock()
	zs := make([]*zombie, 0, len(l.zombies))
	for z := range l.zombies {
		zs = append(zs, z)
	}
	l.mu.Unlock()
	for _, z := range zs {
		z.reset()
	}
}

// Dial opens a TCP connection subject to the link conditions. It matches the
// signature of net.Dialer.DialContext so it can be plugged into WebSocket and
// HTTP clients.
func (l *Link) Dial(ctx context.Context, network, addr string) (net.Conn, error) {
	cond, changed := l.snapshot()
	host, _, _ := net.SplitHostPort(addr)
	switch {
	case cond.DNSFailure:
		return nil, &net.DNSError{Err: "no such host (injected)", Name: host, IsNotFound: true}
	case cond.Down:
		return nil, &net.OpError{Op: "dial", Net: network, Err: errors.New("network is unreachable (injected)")}
	case cond.Blackhole:
		// SYNs disappear: wait until the dial times out or the fault clears.
		select {
		case <-ctx.Done():
			return nil, &net.OpError{Op: "dial", Net: network, Err: os.ErrDeadlineExceeded}
		case <-changed:
			return l.Dial(ctx, network, addr)
		}
	}
	if d := cond.Latency + jitter(cond.Jitter); d > 0 {
		if err := sleepCtx(ctx, d); err != nil {
			return nil, err
		}
	}
	if cond.TLSFailure {
		return nil, &net.OpError{Op: "dial", Net: network, Err: errors.New("remote error: tls: handshake failure (injected)")}
	}
	raw, err := l.dialer.DialContext(ctx, network, addr)
	if err != nil {
		return nil, err
	}
	fc := &faultConn{Conn: raw, link: l, closed: make(chan struct{})}
	l.mu.Lock()
	l.conns[fc] = struct{}{}
	l.mu.Unlock()
	return fc, nil
}

func (l *Link) unregister(fc *faultConn) {
	l.mu.Lock()
	delete(l.conns, fc)
	l.mu.Unlock()
}

// delay computes the artificial delay for transferring n bytes in one
// direction.
func (l *Link) delay(n int) time.Duration {
	c := l.Conditions()
	d := c.Latency/2 + jitter(c.Jitter)/2
	if c.Loss > 0 {
		rto := 200 * time.Millisecond
		for i := 0; i < 6 && rand.Float64() < c.Loss; i++ {
			d += rto
			rto *= 2
		}
	}
	if c.BandwidthKbps > 0 {
		d += time.Duration(n*8) * time.Second / time.Duration(c.BandwidthKbps*1000)
	}
	return d
}

func jitter(max time.Duration) time.Duration {
	if max <= 0 {
		return 0
	}
	return time.Duration(rand.Int64N(int64(max)))
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

type timeoutError struct{}

func (timeoutError) Error() string   { return "i/o timeout (network stalled)" }
func (timeoutError) Timeout() bool   { return true }
func (timeoutError) Temporary() bool { return true }

// faultConn wraps a real TCP connection.
type faultConn struct {
	net.Conn
	link      *Link
	closeOnce sync.Once
	closed    chan struct{}

	mu            sync.Mutex
	readDeadline  time.Time
	writeDeadline time.Time
}

func (c *faultConn) SetDeadline(t time.Time) error {
	c.mu.Lock()
	c.readDeadline, c.writeDeadline = t, t
	c.mu.Unlock()
	return c.Conn.SetDeadline(t)
}

func (c *faultConn) SetReadDeadline(t time.Time) error {
	c.mu.Lock()
	c.readDeadline = t
	c.mu.Unlock()
	return c.Conn.SetReadDeadline(t)
}

func (c *faultConn) SetWriteDeadline(t time.Time) error {
	c.mu.Lock()
	c.writeDeadline = t
	c.mu.Unlock()
	return c.Conn.SetWriteDeadline(t)
}

func (c *faultConn) deadline(read bool) time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	if read {
		return c.readDeadline
	}
	return c.writeDeadline
}

// gate blocks while the link is stalled, honouring the I/O deadline.
func (c *faultConn) gate(read bool) error {
	for {
		cond, changed := c.link.snapshot()
		if !cond.stalled() {
			return nil
		}
		var timeout <-chan time.Time
		if dl := c.deadline(read); !dl.IsZero() {
			t := time.NewTimer(time.Until(dl))
			timeout = t.C
			defer t.Stop()
		}
		select {
		case <-changed:
		case <-c.closed:
			return net.ErrClosed
		case <-timeout:
			return timeoutError{}
		}
	}
}

func (c *faultConn) wait(d time.Duration) error {
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-c.closed:
		return net.ErrClosed
	}
}

func (c *faultConn) Write(b []byte) (int, error) {
	if err := c.gate(false); err != nil {
		return 0, err
	}
	if err := c.wait(c.link.delay(len(b))); err != nil {
		return 0, err
	}
	return c.Conn.Write(b)
}

func (c *faultConn) Read(b []byte) (int, error) {
	select {
	case <-c.closed:
		return 0, net.ErrClosed
	default:
	}
	n, err := c.Conn.Read(b)
	select {
	case <-c.closed:
		return 0, net.ErrClosed
	default:
	}
	if n > 0 {
		if gerr := c.gate(true); gerr != nil {
			return 0, gerr
		}
		if werr := c.wait(c.link.delay(n)); werr != nil {
			return 0, werr
		}
	}
	return n, err
}

func (c *faultConn) Close() error {
	var err error
	c.closeOnce.Do(func() {
		close(c.closed)
		c.link.unregister(c)
		if cond := c.link.Conditions(); cond.stalled() {
			// The FIN would never reach the CPMS: keep the socket half-open.
			// Wake up a reader blocked on the socket first, then hand the
			// socket over to the zombie drainer.
			_ = c.Conn.SetReadDeadline(time.Now())
			go func() {
				time.Sleep(50 * time.Millisecond)
				c.link.addZombie(c.Conn)
			}()
			return
		}
		err = c.Conn.Close()
	})
	return err
}

func (c *faultConn) abort() {
	if tcp, ok := c.Conn.(*net.TCPConn); ok {
		_ = tcp.SetLinger(0)
	}
	c.closeOnce.Do(func() {
		close(c.closed)
		c.link.unregister(c)
		_ = c.Conn.Close()
	})
}

// zombie is a socket the charger already gave up on while the network was
// down. The CPMS side still considers it open. Once the network is back the
// first segment from the CPMS is answered with a RST, as a real TCP stack
// would do.
type zombie struct {
	link *Link
	conn net.Conn
	once sync.Once
	mu   sync.Mutex
	data bool
}

func (l *Link) addZombie(conn net.Conn) {
	z := &zombie{link: l, conn: conn}
	l.mu.Lock()
	l.zombies[z] = struct{}{}
	l.mu.Unlock()
	go z.drain()
}

func (z *zombie) gotData() bool {
	z.mu.Lock()
	defer z.mu.Unlock()
	return z.data
}

func (z *zombie) drain() {
	_ = z.conn.SetDeadline(time.Time{})
	buf := make([]byte, 4096)
	for {
		_, err := z.conn.Read(buf)
		if err != nil {
			z.reset()
			return
		}
		if cond := z.link.Conditions(); !cond.Down && !cond.Blackhole {
			z.reset()
			return
		}
		z.mu.Lock()
		z.data = true
		z.mu.Unlock()
	}
}

func (z *zombie) reset() {
	z.once.Do(func() {
		if tcp, ok := z.conn.(*net.TCPConn); ok {
			_ = tcp.SetLinger(0)
		}
		_ = z.conn.Close()
		z.link.mu.Lock()
		delete(z.link.zombies, z)
		z.link.mu.Unlock()
	})
}

// String renders the active faults for logs and reports.
func (c Conditions) String() string {
	if c.Healthy() {
		return "healthy"
	}
	s := ""
	add := func(f string, a ...any) {
		if s != "" {
			s += ", "
		}
		s += fmt.Sprintf(f, a...)
	}
	if c.Down {
		if c.Silent {
			add("down (silent)")
		} else {
			add("down")
		}
	}
	if c.Blackhole {
		add("blackhole")
	}
	if c.Latency > 0 {
		add("latency %s", c.Latency)
	}
	if c.Jitter > 0 {
		add("jitter %s", c.Jitter)
	}
	if c.Loss > 0 {
		add("loss %.1f%%", c.Loss*100)
	}
	if c.BandwidthKbps > 0 {
		add("bandwidth %dkbps", c.BandwidthKbps)
	}
	if c.DNSFailure {
		add("dns failure")
	}
	if c.TLSFailure {
		add("tls failure")
	}
	return s
}
