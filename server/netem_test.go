package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"flag"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestParseNetemFlags(t *testing.T) {
	var out bytes.Buffer
	o, err := parseNetemFlags(nil, &out)
	want := netemOptions{listen: "127.0.0.1:36200", to: "127.0.0.1:36100", seed: 1, tcp: true}
	if err != nil || o != want {
		t.Fatalf("defaults: %+v, %v", o, err)
	}
	o, err = parseNetemFlags([]string{"-listen", "127.0.0.1:40000", "-to", "localhost:40001", "-delay", "80ms", "-jitter", "20ms",
		"-loss", "2%", "-seed", "7", "-tcp=false"}, &out)
	want = netemOptions{listen: "127.0.0.1:40000", to: "localhost:40001", delay: 80 * time.Millisecond, jitter: 20 * time.Millisecond,
		loss: 2, seed: 7}
	if err != nil || o != want {
		t.Fatalf("all flags: %+v, %v", o, err)
	}
	for in, pct := range map[string]float64{"2": 2, "0.5%": 0.5, "100%": 100, "0": 0} {
		if o, err := parseNetemFlags([]string{"-loss", in}, &out); err != nil || o.loss != pct {
			t.Errorf("-loss %s: %v, %v", in, o.loss, err)
		}
	}
	if o, err := parseNetemFlags([]string{"-listen", "[::1]:40000", "-to", "[::1]:40001"}, &out); err != nil || o.listen != "[::1]:40000" {
		t.Errorf("IPv6 loopback: %+v, %v", o, err)
	}
	for _, args := range [][]string{
		{"-loss", "101%"},
		{"-loss", "-1"},
		{"-loss", "x%"},
		{"-loss", "NaN"},
		{"-delay", "-1ms"},
		{"-delay", "11s"},
		{"-delay", "10ms", "-jitter", "20ms"}, // jitter over the delay
		{"-jitter", "-1ms"},
		{"-to", "127.0.0.1:0"},
		{"-to", "127.0.0.1"},
		{"-listen", "127.0.0.1:x"},
		{"-listen", "127.0.0.1:36100"}, // the same as -to
		{"-listen", "example.org:36200"},
		{"-nope"},
		{"extra"},
	} {
		if _, err := parseNetemFlags(args, &out); err == nil {
			t.Errorf("%v: no error", args)
		}
	}
	if _, err := parseNetemFlags([]string{"-h"}, &out); !errors.Is(err, flag.ErrHelp) {
		t.Fatalf("-h: %v", err)
	}
	if !strings.Contains(out.String(), "usage: open-net netem") {
		t.Fatalf("usage text: %q", out.String())
	}
}

// TestNetemLoopbackOnly: an address that is not loopback, for -listen or -to, needs -lan.
func TestNetemLoopbackOnly(t *testing.T) {
	var out bytes.Buffer
	for _, args := range [][]string{
		{"-listen", "0.0.0.0:36200"},
		{"-listen", ":36200"}, // every interface
		{"-listen", "[::]:36200"},
		{"-listen", "192.0.2.20:36200"},
		{"-listen", "[::ffff:192.0.2.20]:36200"},
		{"-to", "192.0.2.20:36100"},
	} {
		_, err := parseNetemFlags(args, &out)
		if err == nil || !strings.Contains(err.Error(), "-lan") {
			t.Errorf("%v without -lan: %v", args, err)
		}
		if _, err := parseNetemFlags(append([]string{"-lan"}, args...), &out); err != nil {
			t.Errorf("%v with -lan: %v", args, err)
		}
	}

	var stdout, stderr bytes.Buffer
	code := runNetemWith([]string{"-listen", "0.0.0.0:0"}, &stdout, &stderr, make(chan os.Signal))
	if code != 2 {
		t.Fatalf("exit %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "not a loopback address") || !strings.Contains(stderr.String(), "-lan") || stdout.Len() != 0 {
		t.Fatalf("refusal: %q, %q", stderr.String(), stdout.String())
	}
}

// TestImpairmentDelayBounds: every hold is within delay±jitter, both ends are reached, and a seed repeats its draws.
func TestImpairmentDelayBounds(t *testing.T) {
	o := netemOptions{delay: 80 * time.Millisecond, jitter: 20 * time.Millisecond, seed: 42}
	m := newImpairment(o, 0)
	lo, hi := time.Duration(1<<62), time.Duration(0)
	var sum time.Duration
	const n = 20000
	for range n {
		drop, d := m.next()
		if drop {
			t.Fatal("dropped with no loss")
		}
		if d < o.delay-o.jitter || d > o.delay+o.jitter {
			t.Fatalf("hold %v outside %v±%v", d, o.delay, o.jitter)
		}
		lo, hi, sum = min(lo, d), max(hi, d), sum+d
	}
	if lo > 61*time.Millisecond || hi < 99*time.Millisecond {
		t.Fatalf("holds span %v to %v; want close to 60ms to 100ms", lo, hi)
	}
	if mean := sum / n; mean < 79*time.Millisecond || mean > 81*time.Millisecond {
		t.Fatalf("mean hold %v, want about 80ms", mean)
	}

	a, b, c := newImpairment(o, 3), newImpairment(o, 3), newImpairment(netemOptions{delay: o.delay, jitter: o.jitter, seed: 43}, 3)
	same := 0
	for range 100 {
		_, da := a.next()
		_, db := b.next()
		_, dc := c.next()
		if da != db {
			t.Fatal("the same seed and stream drew differently")
		}
		if da == dc {
			same++
		}
	}
	if same > 10 {
		t.Fatalf("another seed drew the same hold %d times in 100", same)
	}

	if _, d := newImpairment(netemOptions{delay: 30 * time.Millisecond, seed: 1}, 0).next(); d != 30*time.Millisecond {
		t.Fatalf("no jitter: hold %v", d)
	}
}

// TestImpairmentLossRatio: over many datagrams with a fixed seed the share dropped is close to -loss; 0% and 100% are exact.
func TestImpairmentLossRatio(t *testing.T) {
	for _, pct := range []float64{2, 10, 50} {
		m := newImpairment(netemOptions{loss: pct, seed: 1}, 0)
		const n = 20000
		lost := 0
		for range n {
			if drop, _ := m.next(); drop {
				lost++
			}
		}
		got := 100 * float64(lost) / n
		if got < pct*0.8 || got > pct*1.2 {
			t.Errorf("-loss %v%%: dropped %.2f%% of %d", pct, got, n)
		}
	}
	for _, pct := range []float64{0, 100} {
		m := newImpairment(netemOptions{loss: pct, seed: 1}, 0)
		for range 1000 {
			if drop, _ := m.next(); drop != (pct == 100) {
				t.Fatalf("-loss %v%%: drop %v", pct, drop)
			}
		}
	}
}

// udpPeer is a test socket on loopback that records what it receives with the time it came.
type udpPeer struct {
	conn *net.UDPConn
	mu   sync.Mutex
	got  []udpGot
}

type udpGot struct {
	data []byte
	from *net.UDPAddr
	at   time.Time
}

func newUDPPeer(t *testing.T) *udpPeer {
	t.Helper()
	c, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	_ = c.SetReadBuffer(1 << 20)
	p := &udpPeer{conn: c}
	go func() {
		buf := make([]byte, 65536)
		for {
			n, from, err := c.ReadFromUDP(buf)
			if err != nil {
				return
			}
			p.mu.Lock()
			p.got = append(p.got, udpGot{append([]byte(nil), buf[:n]...), from, time.Now()})
			p.mu.Unlock()
		}
	}()
	t.Cleanup(func() { c.Close() })
	return p
}

func (p *udpPeer) addr() *net.UDPAddr { return p.conn.LocalAddr().(*net.UDPAddr) }

func (p *udpPeer) received() []udpGot {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]udpGot(nil), p.got...)
}

// waitFor waits until p has n datagrams or the deadline passes, and returns what it has.
func (p *udpPeer) waitFor(n int, d time.Duration) []udpGot {
	end := time.Now().Add(d)
	for {
		got := p.received()
		if len(got) >= n || time.Now().After(end) {
			return got
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func startTestNetem(t *testing.T, o netemOptions, target *net.UDPAddr) *netem {
	t.Helper()
	return startTestNetemWith(t, o, target, nil)
}

// startTestNetemWith is startTestNetem with a chance to change the limits before the proxy starts.
func startTestNetemWith(t *testing.T, o netemOptions, target *net.UDPAddr, set func(*netem)) *netem {
	t.Helper()
	o.listen = "127.0.0.1:0"
	o.to = target.String()
	p, err := newNetem(o)
	if err != nil {
		t.Fatal(err)
	}
	if set != nil {
		set(p)
	}
	if err := p.start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

func seqPacket(i int) []byte { return binary.BigEndian.AppendUint32([]byte("seq:"), uint32(i)) }

func packetSeq(b []byte) (int, bool) {
	if len(b) != 8 || string(b[:4]) != "seq:" {
		return 0, false
	}
	return int(binary.BigEndian.Uint32(b[4:])), true
}

// TestNetemDelayBothDirections: datagrams through the proxy come out unchanged, each way no sooner than delay-jitter after
// they went in and not long after delay+jitter, and the target sees the proxy's socket rather than the game's.
func TestNetemDelayBothDirections(t *testing.T) {
	const delay, jitter = 40 * time.Millisecond, 10 * time.Millisecond
	const slack = 150 * time.Millisecond // scheduling under -race on a busy machine; a timer never fires early
	server, game := newUDPPeer(t), newUDPPeer(t)
	p := startTestNetem(t, netemOptions{delay: delay, jitter: jitter, seed: 5, tcp: false}, server.addr())

	const n = 20
	sent := make([]time.Time, n)
	for i := range n {
		sent[i] = time.Now()
		if _, err := game.conn.WriteToUDP(seqPacket(i), p.Addr()); err != nil {
			t.Fatal(err)
		}
		time.Sleep(3 * time.Millisecond)
	}
	up := server.waitFor(n, 5*time.Second)
	if len(up) != n {
		t.Fatalf("to the target: %d of %d", len(up), n)
	}
	for _, g := range up {
		i, ok := packetSeq(g.data)
		if !ok {
			t.Fatalf("changed on the way: %x", g.data)
		}
		if g.from.Port == game.addr().Port {
			t.Fatal("the target saw the game's own socket")
		}
		if d := g.at.Sub(sent[i]); d < delay-jitter || d > delay+jitter+slack {
			t.Errorf("to the target: datagram %d took %v, want %v±%v", i, d, delay, jitter)
		}
	}

	back := up[0].from // the proxy's socket for this game
	sentBack := make([]time.Time, n)
	for i := range n {
		sentBack[i] = time.Now()
		if _, err := server.conn.WriteToUDP(seqPacket(i), back); err != nil {
			t.Fatal(err)
		}
		time.Sleep(3 * time.Millisecond)
	}
	down := game.waitFor(n, 5*time.Second)
	if len(down) != n {
		t.Fatalf("to the game: %d of %d", len(down), n)
	}
	for _, g := range down {
		i, ok := packetSeq(g.data)
		if !ok {
			t.Fatalf("changed on the way: %x", g.data)
		}
		if g.from.Port != p.Addr().Port {
			t.Fatalf("reply came from %v, not the proxy's address %v", g.from, p.Addr())
		}
		if d := g.at.Sub(sentBack[i]); d < delay-jitter || d > delay+jitter+slack {
			t.Errorf("to the game: datagram %d took %v, want %v±%v", i, d, delay, jitter)
		}
	}
	if s := p.toTarget.String(); !strings.Contains(s, "20 in, 0 dropped") || !strings.Contains(s, "20 sent") {
		t.Errorf("counts to the target: %s", s)
	}
}

// TestNetemLossBothDirections: over many datagrams with a fixed seed, each direction drops close to -loss, and only the
// datagrams the seeded generator picked: the same seed and traffic drop the same ones.
func TestNetemLossBothDirections(t *testing.T) {
	const n, pct = 1000, 10.0
	o := netemOptions{loss: pct, seed: 42, tcp: false}
	server, game := newUDPPeer(t), newUDPPeer(t)
	p := startTestNetem(t, o, server.addr())

	// The first session's streams are 0 (to the target) and 1 (to the game); see newImpairment.
	predict := func(stream uint64) map[int]bool {
		m, keep := newImpairment(o, stream), map[int]bool{}
		for i := range n {
			if drop, _ := m.next(); !drop {
				keep[i] = true
			}
		}
		return keep
	}
	check := func(dir string, got []udpGot, keep map[int]bool) {
		t.Helper()
		lost := n - len(got)
		if ratio := 100 * float64(lost) / n; ratio < pct*0.6 || ratio > pct*1.4 {
			t.Errorf("%s: %d of %d lost (%.1f%%), want about %v%%", dir, lost, n, ratio, pct)
		}
		for _, g := range got {
			if i, ok := packetSeq(g.data); !ok || !keep[i] {
				t.Fatalf("%s: datagram %d arrived but the seed drops it", dir, i)
			}
		}
		if len(got) != len(keep) {
			t.Logf("%s: %d arrived, the seed keeps %d (the rest lost on loopback itself)", dir, len(got), len(keep))
		}
	}

	keepUp := predict(0)
	for i := range n {
		if _, err := game.conn.WriteToUDP(seqPacket(i), p.Addr()); err != nil {
			t.Fatal(err)
		}
		if i%50 == 49 {
			time.Sleep(time.Millisecond)
		}
	}
	up := server.waitFor(len(keepUp), 5*time.Second)
	check("to the target", up, keepUp)
	if len(up) == 0 {
		t.Fatal("nothing reached the target")
	}

	keepDown := predict(1)
	back := up[0].from
	for i := range n {
		if _, err := server.conn.WriteToUDP(seqPacket(i), back); err != nil {
			t.Fatal(err)
		}
		if i%50 == 49 {
			time.Sleep(time.Millisecond)
		}
	}
	check("to the game", game.waitFor(len(keepDown), 5*time.Second), keepDown)
}

// TestNetemSessions: each game socket gets its own socket towards the target, over the limit datagrams are dropped, and
// a quiet one is forgotten.
func TestNetemSessions(t *testing.T) {
	server := newUDPPeer(t)
	p := startTestNetemWith(t, netemOptions{seed: 1, tcp: false}, server.addr(), func(p *netem) { p.maxSessions = 2 })
	games := []*udpPeer{newUDPPeer(t), newUDPPeer(t), newUDPPeer(t)}
	for i, g := range games {
		if _, err := g.conn.WriteToUDP(seqPacket(i), p.Addr()); err != nil {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	server.waitFor(2, 5*time.Second)
	time.Sleep(50 * time.Millisecond) // time for a third datagram that should not come
	got := server.received()
	if len(got) != 2 || got[0].from.Port == got[1].from.Port {
		t.Fatalf("target saw %d datagrams: %+v", len(got), got)
	}
	if p.refused.Load() != 1 || p.sessionCount() != 2 {
		t.Fatalf("refused %d, sessions %d", p.refused.Load(), p.sessionCount())
	}

	q := startTestNetemWith(t, netemOptions{seed: 1, tcp: false}, server.addr(), func(p *netem) { p.idle = 40 * time.Millisecond })
	if _, err := games[0].conn.WriteToUDP(seqPacket(9), q.Addr()); err != nil {
		t.Fatal(err)
	}
	end := time.Now().Add(5 * time.Second)
	for q.sessionCount() != 0 {
		if time.Now().After(end) {
			t.Fatal("a quiet game socket was not forgotten")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestNetemRepliesKeepASessionAlive: a game socket that only receives is not forgotten while the target keeps sending.
func TestNetemRepliesKeepASessionAlive(t *testing.T) {
	server := newUDPPeer(t)
	game := newUDPPeer(t)
	p := startTestNetemWith(t, netemOptions{seed: 1, tcp: false}, server.addr(), func(p *netem) { p.idle = 300 * time.Millisecond })
	if _, err := game.conn.WriteToUDP(seqPacket(0), p.Addr()); err != nil {
		t.Fatal(err)
	}
	from := server.waitFor(1, 5*time.Second)
	if len(from) != 1 {
		t.Fatal("the target saw nothing")
	}
	for i := 1; i <= 15; i++ { // 900 ms in all, three times the idle time, the game sending nothing
		if _, err := server.conn.WriteToUDP(seqPacket(i), from[0].from); err != nil {
			t.Fatal(err)
		}
		time.Sleep(60 * time.Millisecond)
		if p.sessionCount() != 1 {
			t.Fatalf("the game socket was forgotten after %d replies", i)
		}
	}
	if got := game.waitFor(15, 5*time.Second); len(got) != 15 {
		t.Fatalf("the game got %d of 15 replies", len(got))
	}
	end := time.Now().Add(5 * time.Second)
	for p.sessionCount() != 0 { // quiet in both directions now
		if time.Now().After(end) {
			t.Fatal("a quiet game socket was not forgotten")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestNetemSurvivesASocketItCannotMake: when the socket towards the target cannot be made, that datagram is refused and
// counted, and the proxy goes on.
func TestNetemSurvivesASocketItCannotMake(t *testing.T) {
	server := newUDPPeer(t)
	game := newUDPPeer(t)
	var failing atomic.Bool
	failing.Store(true)
	p := startTestNetemWith(t, netemOptions{seed: 1, tcp: false}, server.addr(), func(p *netem) {
		p.dial = func(to *net.UDPAddr) (*net.UDPConn, error) {
			if failing.Load() {
				return nil, errors.New("too many open files")
			}
			return net.DialUDP("udp", nil, to)
		}
	})
	if _, err := game.conn.WriteToUDP(seqPacket(1), p.Addr()); err != nil {
		t.Fatal(err)
	}
	end := time.Now().Add(5 * time.Second)
	for p.refused.Load() != 1 {
		if time.Now().After(end) {
			t.Fatal("the datagram was not counted as refused")
		}
		time.Sleep(5 * time.Millisecond)
	}
	select {
	case err := <-p.Err():
		t.Fatalf("the proxy stopped: %v", err)
	default:
	}
	failing.Store(false)
	if _, err := game.conn.WriteToUDP(seqPacket(2), p.Addr()); err != nil {
		t.Fatal(err)
	}
	if got := server.waitFor(1, 5*time.Second); len(got) != 1 {
		t.Fatalf("the target saw %d datagrams after the socket could be made", len(got))
	}
}

// TestNetemTCPPassThrough: TCP on the -listen port reaches -to unchanged, so a game can use the proxy as its server address.
func TestNetemTCPPassThrough(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { io.Copy(c, c); c.Close() }()
		}
	}()
	target := ln.Addr().(*net.TCPAddr)
	p := startTestNetem(t, netemOptions{seed: 1, tcp: true, delay: 50 * time.Millisecond}, &net.UDPAddr{IP: target.IP, Port: target.Port})
	c, err := net.Dial("tcp", p.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(5 * time.Second))
	msg := []byte("HELLO through the proxy")
	if _, err := c.Write(msg); err != nil {
		t.Fatal(err)
	}
	back := make([]byte, len(msg))
	if _, err := io.ReadFull(c, back); err != nil || !bytes.Equal(back, msg) {
		t.Fatalf("echo %q, %v", back, err)
	}

	q := startTestNetem(t, netemOptions{seed: 1, tcp: false}, &net.UDPAddr{IP: target.IP, Port: target.Port})
	if c, err := net.DialTimeout("tcp", q.Addr().String(), time.Second); err == nil {
		c.Close()
		t.Fatal("-tcp=false still accepted TCP")
	}
}

// portListener stands in for net.Listen and net.ListenPacket: it opens real sockets, but refuses the ones a test picks, and
// remembers what it was asked for and what it opened.
type portListener struct {
	refuseTCP, refuseUDP func(port string) bool // nil refuses nothing
	anyTCP               bool                   // open a free TCP port whatever was asked for, so no other program can be in the way
	tcpAsked, udpAsked   []string               // ports, in order
	opened               []net.Listener
}

var errPortRefused = errors.New("port refused by the test")

func (l *portListener) tcp(network, address string) (net.Listener, error) {
	_, port, _ := net.SplitHostPort(address)
	l.tcpAsked = append(l.tcpAsked, port)
	if l.refuseTCP != nil && l.refuseTCP(port) {
		return nil, errPortRefused
	}
	if l.anyTCP {
		address = "127.0.0.1:0"
	}
	ln, err := net.Listen(network, address)
	if err == nil {
		l.opened = append(l.opened, ln)
	}
	return ln, err
}

func (l *portListener) udp(network, address string) (net.PacketConn, error) {
	_, port, _ := net.SplitHostPort(address)
	l.udpAsked = append(l.udpAsked, port)
	if l.refuseUDP != nil && l.refuseUDP(port) {
		return nil, errPortRefused
	}
	return net.ListenPacket(network, address)
}

// checkTCPClosed fails for a TCP listener that is still open, apart from keep.
func (l *portListener) checkTCPClosed(t *testing.T, keep net.Listener) {
	t.Helper()
	for _, ln := range l.opened {
		if ln == keep {
			continue
		}
		if err := ln.Close(); !errors.Is(err, net.ErrClosed) {
			t.Errorf("the TCP listener on %v was left open", ln.Addr())
		}
	}
}

// bindNetem binds a proxy on listen through l and closes its sockets when the test ends.
func bindNetem(t *testing.T, l *portListener, listen string, tcp bool) (*netem, error) {
	t.Helper()
	p, err := newNetem(netemOptions{listen: listen, to: "127.0.0.1:9", tcp: tcp})
	if err != nil {
		t.Fatal(err)
	}
	p.listenTCP, p.listenUDP = l.tcp, l.udp
	err = p.start()
	if err == nil {
		t.Cleanup(p.Close)
	}
	return p, err
}

// TestNetemFreePortReservedForTCP: with port 0 the proxy starts although every port UDP would pick is reserved for TCP, as on
// Windows, where free UDP ports come in a row and TCP ports are reserved in blocks. So TCP has to pick the port.
func TestNetemFreePortReservedForTCP(t *testing.T) {
	l := &portListener{refuseTCP: func(port string) bool { return port != "0" }}
	p, err := bindNetem(t, l, "127.0.0.1:0", true)
	if err != nil {
		t.Fatalf("no free port found: %v (TCP asked for %v)", err, l.tcpAsked)
	}
	if tcp, udp := p.tcp.Addr().(*net.TCPAddr).Port, p.Addr().Port; tcp != udp || udp == 0 {
		t.Fatalf("TCP on port %d, UDP on port %d", tcp, udp)
	}
}

// TestNetemFreePortTakenForUDP: when the port TCP got is taken for UDP, the proxy lets it go and tries another; when that
// never ends, it gives up with the error and leaves nothing open.
func TestNetemFreePortTakenForUDP(t *testing.T) {
	left := 3
	l := &portListener{refuseUDP: func(string) bool { left--; return left >= 0 }}
	p, err := bindNetem(t, l, "127.0.0.1:0", true)
	if err != nil {
		t.Fatalf("no free port found after 3 taken ones: %v", err)
	}
	// More than 4 when another program has a UDP port TCP got.
	if len(l.udpAsked) < 4 || p.tcp.Addr().(*net.TCPAddr).Port != p.Addr().Port {
		t.Fatalf("UDP asked for %v; TCP on %v, UDP on %v", l.udpAsked, p.tcp.Addr(), p.Addr())
	}
	l.checkTCPClosed(t, p.tcp)

	l = &portListener{refuseUDP: func(string) bool { return true }}
	if _, err := bindNetem(t, l, "127.0.0.1:0", true); !errors.Is(err, errPortRefused) {
		t.Fatalf("every UDP port taken: %v", err)
	}
	if n := len(l.udpAsked); n < 2 || n > 100 {
		t.Fatalf("gave up after %d tries", n)
	}
	l.checkTCPClosed(t, nil)
}

// TestNetemGivenPortTaken: a port named in -listen is tried once, never swapped for another, whichever of TCP and UDP has it.
func TestNetemGivenPortTaken(t *testing.T) {
	const addr, port = "127.0.0.1:36200", "36200" // never opened
	refuse := func(string) bool { return true }

	l := &portListener{refuseUDP: refuse, anyTCP: true}
	if _, err := bindNetem(t, l, addr, true); !errors.Is(err, errPortRefused) {
		t.Fatalf("UDP port taken: %v", err)
	}
	if len(l.tcpAsked) != 1 || l.tcpAsked[0] != port || len(l.udpAsked) != 1 {
		t.Fatalf("TCP asked for %v, want only %s; UDP asked for %v, want one try", l.tcpAsked, port, l.udpAsked)
	}
	if _, got, _ := net.SplitHostPort(l.opened[0].Addr().String()); l.udpAsked[0] != got {
		t.Fatalf("UDP asked for %s, TCP is on %s", l.udpAsked[0], got)
	}
	l.checkTCPClosed(t, nil)

	l = &portListener{refuseTCP: refuse}
	if _, err := bindNetem(t, l, addr, true); !errors.Is(err, errPortRefused) {
		t.Fatalf("TCP port taken: %v", err)
	}
	if len(l.tcpAsked) != 1 || l.tcpAsked[0] != port {
		t.Fatalf("TCP asked for %v, want only %s", l.tcpAsked, port)
	}
}

// TestNetemUDPOnly: with -tcp=false no TCP port is asked for.
func TestNetemUDPOnly(t *testing.T) {
	l := &portListener{}
	p, err := bindNetem(t, l, "127.0.0.1:0", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(l.tcpAsked) != 0 || p.tcp != nil || p.Addr().Port == 0 {
		t.Fatalf("TCP asked for %v, listener %v, UDP on %v", l.tcpAsked, p.tcp, p.Addr())
	}
}

// TestRunNetemBannerAndStop: the settings are printed at start, and a stop signal (Ctrl-C) ends the proxy with exit 0 and
// a count of what it passed and dropped.
func TestRunNetemBannerAndStop(t *testing.T) {
	var stdout, stderr syncBuf
	stop := make(chan os.Signal, 1)
	code := make(chan int, 1)
	go func() {
		code <- runNetemWith([]string{"-listen", "127.0.0.1:0", "-to", "127.0.0.1:9", "-delay", "80ms", "-jitter", "20ms", "-loss", "2%",
			"-seed", "7"}, &stdout, &stderr, stop)
	}()
	end := time.Now().Add(5 * time.Second)
	for !strings.Contains(stdout.String(), "Ctrl-C") {
		if time.Now().After(end) {
			t.Fatalf("no banner: %q, %q", stdout.String(), stderr.String())
		}
		time.Sleep(5 * time.Millisecond)
	}
	banner := stdout.String()
	for _, want := range []string{"Listen   127.0.0.1:", "To       127.0.0.1:9", "80ms, jitter 20ms (each way: 60ms to 100ms)", "Loss     2% (each way)",
		"Seed     7", "TCP passed through"} {
		if !strings.Contains(banner, want) {
			t.Errorf("banner lacks %q:\n%s", want, banner)
		}
	}
	stop <- os.Interrupt
	select {
	case c := <-code:
		if c != 0 {
			t.Fatalf("exit %d: %s", c, stderr.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("did not stop")
	}
	if !strings.Contains(stdout.String(), "To the game: 0 in, 0 dropped, 0 sent.") {
		t.Fatalf("counts: %q", stdout.String())
	}
}
