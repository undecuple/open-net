package main

// `open-net netem`: a bad-network UDP proxy for local testing. Two copies of a game on one PC see a perfect network, so lag and
// loss bugs hide. netem sits between a game and a server (or between two programs that talk UDP), and holds back or drops
// datagrams in both directions: a fixed delay, a random jitter around it and a loss ratio, drawn from a seeded generator so a
// run can be repeated. It listens on loopback only unless -lan is given, needs no root, and passes TCP on the same port
// through unchanged so a game can be pointed at it in place of the server. See docs/dev-server.md.

import (
	"container/heap"
	"errors"
	"flag"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/netip"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	netemDefaultListen = "127.0.0.1:36200"
	netemDefaultTo     = "127.0.0.1:36100" // the port of `open-net dev`
	netemDefaultSeed   = 1
	netemMaxDelay      = 10 * time.Second
	netemMaxSessions   = 256             // game sockets seen at once; more are dropped
	netemMaxQueued     = 4096            // datagrams held back per direction of a session; more are dropped
	netemIdle          = 2 * time.Minute // a game socket with no traffic in either direction for this long is forgotten
	netemDialTimeout   = 5 * time.Second // for a TCP connection to -to
	netemSocketBuffer  = 1 << 20         // asked for, not required
	netemMaxDatagram   = 65535
)

// netemOptions are the flags of `open-net netem`.
type netemOptions struct {
	listen string
	to     string
	delay  time.Duration
	jitter time.Duration
	loss   float64 // percent, 0 to 100
	seed   uint64
	lan    bool
	tcp    bool
}

// percentValue is a flag that reads "2%", "2" or "0.5%" as a percentage from 0 to 100.
type percentValue struct{ p *float64 }

func (v percentValue) String() string {
	if v.p == nil {
		return "0%"
	}
	return formatPercent(*v.p)
}

func (v percentValue) Set(s string) error {
	f, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(s), "%"), 64)
	if err != nil || f != f || f < 0 || f > 100 { // f != f: NaN
		return errors.New("want a percentage from 0 to 100, such as 2%")
	}
	*v.p = f
	return nil
}

func formatPercent(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) + "%" }

// parseNetemFlags reads the arguments after "netem". Usage and errors go to out. flag.ErrHelp is returned for -h.
func parseNetemFlags(args []string, out io.Writer) (netemOptions, error) {
	o := netemOptions{seed: netemDefaultSeed, tcp: true}
	fs := flag.NewFlagSet("open-net netem", flag.ContinueOnError)
	fs.SetOutput(out)
	fs.Usage = func() {
		fmt.Fprintln(out, "usage: open-net netem [-listen ADDR] [-to ADDR] [-delay D] [-jitter D] [-loss P%] [-seed N] [-lan] [-tcp=false]")
		fmt.Fprintln(out, "A UDP proxy that delays and drops datagrams both ways, for testing a game on a bad network. See docs/dev-server.md.")
		fs.PrintDefaults()
	}
	fs.StringVar(&o.listen, "listen", netemDefaultListen, "address the game sends to, `host:port`; loopback unless -lan")
	fs.StringVar(&o.to, "to", netemDefaultTo, "address datagrams are passed on to, `host:port` (the default is open-net dev's); loopback unless -lan")
	fs.DurationVar(&o.delay, "delay", 0, "time each datagram is held back, each way, such as 80ms")
	fs.DurationVar(&o.jitter, "jitter", 0, "random change to the delay, up to this much either way, such as 20ms; at most -delay")
	fs.Var(percentValue{&o.loss}, "loss", "share of datagrams dropped, each way, such as 2%")
	fs.Uint64Var(&o.seed, "seed", netemDefaultSeed, "seed of the random generator: the same seed and traffic drop and delay the same datagrams")
	fs.BoolVar(&o.lan, "lan", false, "allow addresses that are not loopback, so the proxy can be reached from, or pass to, other machines")
	fs.BoolVar(&o.tcp, "tcp", true, "also pass TCP on the -listen port to -to, unchanged, so a game can use the proxy as its server address")
	if err := fs.Parse(args); err != nil {
		return o, err
	}
	if fs.NArg() > 0 {
		return o, fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	if o.delay < 0 || o.delay > netemMaxDelay {
		return o, fmt.Errorf("-delay must be from 0 to %v", netemMaxDelay)
	}
	if o.jitter < 0 || o.jitter > o.delay {
		return o, errors.New("-jitter must be from 0 to -delay")
	}
	listen, err := netemAddr("-listen", o.listen, o.lan, true)
	if err != nil {
		return o, err
	}
	to, err := netemAddr("-to", o.to, o.lan, false)
	if err != nil {
		return o, err
	}
	if listen == to {
		return o, errors.New("-listen and -to are the same address")
	}
	return o, nil
}

// netemAddr checks one address flag: an IP address (or localhost) and a port. Without -lan it must be a loopback address;
// an empty host means every interface, which is not. Port 0 is allowed only where zeroPort is (-listen: any free port).
func netemAddr(name, s string, lan, zeroPort bool) (netip.AddrPort, error) {
	host, portText, err := net.SplitHostPort(s)
	if err != nil {
		return netip.AddrPort{}, fmt.Errorf("%s: %v", name, err)
	}
	port, err := strconv.ParseUint(portText, 10, 16)
	if err != nil || port == 0 && !zeroPort {
		return netip.AddrPort{}, fmt.Errorf("%s: bad port %q", name, portText)
	}
	var ip netip.Addr
	switch host {
	case "":
		ip = netip.IPv4Unspecified()
	case "localhost":
		ip = netip.AddrFrom4([4]byte{127, 0, 0, 1})
	default:
		if ip, err = netip.ParseAddr(host); err != nil || ip.Zone() != "" {
			return netip.AddrPort{}, fmt.Errorf("%s: %q is not an IP address", name, host)
		}
	}
	ip = ip.Unmap()
	if !lan && !ip.IsLoopback() {
		return netip.AddrPort{}, fmt.Errorf("%s: %s is not a loopback address; add -lan to allow it (anyone who can reach the port can then use the proxy)", name, s)
	}
	return netip.AddrPortFrom(ip, uint16(port)), nil
}

// impairment decides the fate of the datagrams of one direction of one session. It is not safe for concurrent use: each one
// is used by one goroutine.
type impairment struct {
	delay, jitter time.Duration
	loss          float64 // probability, 0 to 1
	rng           *rand.Rand
}

// newImpairment is the impairment of stream number stream under seed. Streams are numbered per session in the order sessions
// are made: 2k for the k-th session's datagrams to -to, 2k+1 for those back to the game. So a run with the same seed and the
// same traffic makes the same decisions.
func newImpairment(o netemOptions, stream uint64) *impairment {
	return &impairment{delay: o.delay, jitter: o.jitter, loss: o.loss / 100, rng: rand.New(rand.NewPCG(o.seed, stream))}
}

// next decides one datagram: whether it is dropped, and if not, how long it is held back, from delay-jitter to delay+jitter.
func (m *impairment) next() (drop bool, hold time.Duration) {
	if m.loss > 0 {
		drop = m.rng.Float64() < m.loss
	}
	hold = m.delay
	if m.jitter > 0 {
		hold += time.Duration(m.rng.Int64N(2*int64(m.jitter)+1)) - m.jitter
	}
	return drop, hold
}

// netemCounts are the counters of one direction.
type netemCounts struct {
	in, lost, full, out atomic.Int64
}

func (c *netemCounts) String() string {
	in, lost, full := c.in.Load(), c.lost.Load(), c.full.Load()
	s := fmt.Sprintf("%d in, %d dropped", in, lost)
	if in > 0 {
		s += fmt.Sprintf(" (%.1f%%)", 100*float64(lost)/float64(in))
	}
	if full > 0 {
		s += fmt.Sprintf(", %d over the queue limit", full)
	}
	return s + fmt.Sprintf(", %d sent", c.out.Load())
}

// heldDatagram is one datagram waiting in a delayLine.
type heldDatagram struct {
	due  time.Time
	seq  uint64 // ties keep arrival order
	data []byte
}

type heldQueue []heldDatagram

func (q heldQueue) Len() int { return len(q) }
func (q heldQueue) Less(i, j int) bool {
	if !q[i].due.Equal(q[j].due) {
		return q[i].due.Before(q[j].due)
	}
	return q[i].seq < q[j].seq
}
func (q heldQueue) Swap(i, j int) { q[i], q[j] = q[j], q[i] }
func (q *heldQueue) Push(x any)   { *q = append(*q, x.(heldDatagram)) }
func (q *heldQueue) Pop() any {
	old := *q
	x := old[len(old)-1]
	*q = old[:len(old)-1]
	return x
}

// delayLine holds datagrams until they are due and sends them in order of due time, from one goroutine (run). With no
// jitter that is the order they came in; with jitter a later datagram can overtake an earlier one, as on a real network.
type delayLine struct {
	mu     sync.Mutex
	q      heldQueue
	seq    uint64
	wake   chan struct{}
	send   func([]byte) error
	counts *netemCounts
}

func newDelayLine(send func([]byte) error, counts *netemCounts) *delayLine {
	return &delayLine{wake: make(chan struct{}, 1), send: send, counts: counts}
}

// push queues a copy of data to be sent at due. A full queue drops it.
func (l *delayLine) push(data []byte, due time.Time) {
	l.mu.Lock()
	if len(l.q) >= netemMaxQueued {
		l.mu.Unlock()
		l.counts.full.Add(1)
		return
	}
	l.seq++
	heap.Push(&l.q, heldDatagram{due: due, seq: l.seq, data: append([]byte(nil), data...)})
	l.mu.Unlock()
	select {
	case l.wake <- struct{}{}:
	default:
	}
}

// run sends datagrams as they fall due until done is closed.
func (l *delayLine) run(done <-chan struct{}) {
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()
	for {
		l.mu.Lock()
		var wait time.Duration = -1
		var ready []byte
		if len(l.q) > 0 {
			if wait = time.Until(l.q[0].due); wait <= 0 {
				ready = heap.Pop(&l.q).(heldDatagram).data
			}
		}
		l.mu.Unlock()
		if ready != nil {
			if l.send(ready) == nil {
				l.counts.out.Add(1)
			}
			continue
		}
		var tick <-chan time.Time
		if wait > 0 {
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(wait)
			tick = timer.C
		}
		select {
		case <-done:
			return
		case <-l.wake:
		case <-tick:
		}
	}
}

// netemSession is one game socket seen on -listen, with its own socket towards -to: the target sees one address per game
// socket, as it would behind a router.
type netemSession struct {
	game     *net.UDPAddr
	upstream *net.UDPConn
	toTarget *impairment // used only by the -listen reader
	toGame   *impairment // used only by this session's reader
	up, down *delayLine
	last     atomic.Int64  // unix nanoseconds of the last datagram from the game
	done     chan struct{} // closed when upstream is: ends both delay lines
}

// netem is a running proxy.
type netem struct {
	opts        netemOptions
	target      *net.UDPAddr
	udp         *net.UDPConn
	tcp         net.Listener // nil with -tcp=false
	idle        time.Duration
	maxSessions int
	dial        func(*net.UDPAddr) (*net.UDPConn, error) // a socket towards -to for a new game socket; tests replace it
	listenTCP   listenTCPFunc                            // net.Listen; tests replace it
	listenUDP   listenUDPFunc                            // net.ListenPacket; tests replace it

	mu       sync.Mutex
	sessions map[netip.AddrPort]*netemSession
	streams  uint64 // sessions made so far
	tcpConns map[net.Conn]struct{}
	closed   bool

	toTarget, toGame netemCounts
	refused          atomic.Int64 // datagrams from a new game socket that got no session: the limit was reached or no socket could be made

	done chan struct{}
	errc chan error
	wg   sync.WaitGroup
}

// startNetem binds -listen (UDP, and TCP on the same port unless -tcp=false) and starts passing datagrams. o must have come
// through parseNetemFlags.
func startNetem(o netemOptions) (*netem, error) {
	p, err := newNetem(o)
	if err != nil {
		return nil, err
	}
	if err := p.start(); err != nil {
		return nil, err
	}
	return p, nil
}

// newNetem is a proxy with the default limits, not yet started; tests change idle and maxSessions before start.
func newNetem(o netemOptions) (*netem, error) {
	to, err := netemAddr("-to", o.to, o.lan, false)
	if err != nil {
		return nil, err
	}
	return &netem{
		opts:        o,
		target:      net.UDPAddrFromAddrPort(to),
		idle:        netemIdle,
		maxSessions: netemMaxSessions,
		dial:        func(to *net.UDPAddr) (*net.UDPConn, error) { return net.DialUDP("udp", nil, to) },
		listenTCP:   net.Listen,
		listenUDP:   net.ListenPacket,
		sessions:    make(map[netip.AddrPort]*netemSession),
		tcpConns:    make(map[net.Conn]struct{}),
		done:        make(chan struct{}),
		errc:        make(chan error, 2),
	}, nil
}

// start binds the listeners and starts the goroutines.
func (p *netem) start() error {
	listen, err := netemAddr("-listen", p.opts.listen, p.opts.lan, true)
	if err != nil {
		return err
	}
	if err := p.bind(listen); err != nil {
		return err
	}
	p.wg.Add(2)
	go p.serveUDP()
	go p.reap()
	if p.tcp != nil {
		p.wg.Add(1)
		go p.serveTCP()
	}
	return nil
}

// bind opens the UDP socket and, with -tcp, the TCP listener on the same port.
func (p *netem) bind(listen netip.AddrPort) error {
	var pc net.PacketConn
	var err error
	if p.opts.tcp {
		p.tcp, pc, err = listenTCPAndUDP(p.listenTCP, p.listenUDP, listen.Addr().String(), int(listen.Port()))
	} else {
		pc, err = p.listenUDP("udp", listen.String())
	}
	if err != nil {
		return err
	}
	p.udp = pc.(*net.UDPConn)
	_ = p.udp.SetReadBuffer(netemSocketBuffer)
	return nil
}

// Addr is the UDP address the proxy listens on.
func (p *netem) Addr() *net.UDPAddr { return p.udp.LocalAddr().(*net.UDPAddr) }

// Err delivers the error that stopped a listener early.
func (p *netem) Err() <-chan error { return p.errc }

// Close stops the proxy, drops what is still held back and waits for its goroutines.
func (p *netem) Close() {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	p.closed = true
	close(p.done)
	p.udp.Close()
	if p.tcp != nil {
		p.tcp.Close()
	}
	for _, s := range p.sessions {
		s.upstream.Close()
	}
	for c := range p.tcpConns {
		c.Close()
	}
	p.mu.Unlock()
	p.wg.Wait()
}

// serveUDP reads datagrams from games and queues them towards -to.
func (p *netem) serveUDP() {
	defer p.wg.Done()
	buf := make([]byte, netemMaxDatagram)
	for {
		n, from, err := p.udp.ReadFromUDPAddrPort(buf)
		if err != nil {
			if !p.stopping() {
				if errors.Is(err, net.ErrClosed) {
					p.fail(err)
					return
				}
				time.Sleep(time.Millisecond) // such as ICMP port unreachable reported on a later read; do not spin
				continue
			}
			return
		}
		s := p.session(from)
		if s == nil {
			p.refused.Add(1)
			continue
		}
		s.last.Store(time.Now().UnixNano())
		p.toTarget.in.Add(1)
		drop, hold := s.toTarget.next()
		if drop {
			p.toTarget.lost.Add(1)
			continue
		}
		s.up.push(buf[:n], time.Now().Add(hold))
	}
}

// session finds or makes the session of a game socket. It returns nil when the session limit is reached, the proxy is
// stopping or no socket towards -to could be made (out of file descriptors, say): the datagram is then counted as refused
// and the proxy goes on.
func (p *netem) session(from netip.AddrPort) *netemSession {
	from = netip.AddrPortFrom(from.Addr().Unmap(), from.Port())
	p.mu.Lock()
	defer p.mu.Unlock()
	if s := p.sessions[from]; s != nil {
		return s
	}
	if p.closed || len(p.sessions) >= p.maxSessions {
		return nil
	}
	up, err := p.dial(p.target)
	if err != nil {
		return nil
	}
	_ = up.SetReadBuffer(netemSocketBuffer)
	k := p.streams
	p.streams++
	s := &netemSession{
		game:     net.UDPAddrFromAddrPort(from),
		upstream: up,
		toTarget: newImpairment(p.opts, 2*k),
		toGame:   newImpairment(p.opts, 2*k+1),
		done:     make(chan struct{}),
	}
	s.up = newDelayLine(func(b []byte) error { _, err := up.Write(b); return err }, &p.toTarget)
	s.down = newDelayLine(func(b []byte) error { _, err := p.udp.WriteToUDP(b, s.game); return err }, &p.toGame)
	s.last.Store(time.Now().UnixNano())
	p.sessions[from] = s
	p.wg.Add(3)
	go func() { defer p.wg.Done(); s.up.run(s.done) }()
	go func() { defer p.wg.Done(); s.down.run(s.done) }()
	go p.serveSession(s)
	return s
}

// serveSession reads what -to sends back to one game socket and queues it towards the game.
func (p *netem) serveSession(s *netemSession) {
	defer p.wg.Done()
	defer close(s.done)
	buf := make([]byte, netemMaxDatagram)
	for {
		n, err := s.upstream.Read(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			time.Sleep(time.Millisecond) // nothing listening on -to yet (ICMP port unreachable); do not spin on a repeating error
			continue
		}
		s.last.Store(time.Now().UnixNano()) // traffic in either direction keeps the game socket
		p.toGame.in.Add(1)
		drop, hold := s.toGame.next()
		if drop {
			p.toGame.lost.Add(1)
			continue
		}
		s.down.push(buf[:n], time.Now().Add(hold))
	}
}

// reap forgets game sockets that have been quiet for p.idle.
func (p *netem) reap() {
	defer p.wg.Done()
	every := p.idle / 4
	if every <= 0 {
		every = time.Millisecond
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-p.done:
			return
		case now := <-t.C:
			p.mu.Lock()
			for k, s := range p.sessions {
				if now.Sub(time.Unix(0, s.last.Load())) > p.idle {
					s.upstream.Close() // ends serveSession and, through s.done, the session's delay lines
					delete(p.sessions, k)
				}
			}
			p.mu.Unlock()
		}
	}
}

// sessionCount is the number of game sockets currently known.
func (p *netem) sessionCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.sessions)
}

// serveTCP passes TCP connections on the -listen port to -to unchanged: the game's connection to a server, whose reliable
// stream would hide loss anyway.
func (p *netem) serveTCP() {
	defer p.wg.Done()
	for {
		c, err := p.tcp.Accept()
		if err != nil {
			if !p.stopping() {
				var ne net.Error
				if errors.As(err, &ne) && ne.Timeout() {
					continue
				}
				p.fail(err)
			}
			return
		}
		p.wg.Add(1)
		go p.pipeTCP(c)
	}
}

func (p *netem) pipeTCP(c net.Conn) {
	defer p.wg.Done()
	if !p.track(c) {
		return
	}
	defer p.untrack(c)
	u, err := net.DialTimeout("tcp", p.target.String(), netemDialTimeout)
	if err != nil {
		return
	}
	if !p.track(u) {
		return
	}
	defer p.untrack(u)
	ended := make(chan struct{}, 2)
	go func() { io.Copy(u, c); ended <- struct{}{} }()
	go func() { io.Copy(c, u); ended <- struct{}{} }()
	<-ended // either side closing ends both
	c.Close()
	u.Close()
	<-ended
}

// track registers a TCP connection so Close can end it; it closes c and returns false if the proxy is stopping.
func (p *netem) track(c net.Conn) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		c.Close()
		return false
	}
	p.tcpConns[c] = struct{}{}
	return true
}

func (p *netem) untrack(c net.Conn) {
	c.Close()
	p.mu.Lock()
	delete(p.tcpConns, c)
	p.mu.Unlock()
}

func (p *netem) stopping() bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

func (p *netem) fail(err error) {
	select {
	case p.errc <- err:
	default:
	}
}

// renderNetemBanner is the text printed when the proxy is up: its settings, and where to point the game.
func renderNetemBanner(o netemOptions, listen string) string {
	var w strings.Builder
	fmt.Fprintf(&w, "open-net netem: a bad-network proxy for testing. It delays and drops UDP datagrams both ways.\n\n")
	if o.lan {
		fmt.Fprintf(&w, "WARNING: -lan allows addresses that are not loopback. Anyone who can reach %s can send through this proxy.\n\n", listen)
	}
	tcp := "UDP only"
	if o.tcp {
		tcp = "UDP; TCP passed through unchanged"
	}
	fmt.Fprintf(&w, "  Listen   %s (%s)\n", listen, tcp)
	fmt.Fprintf(&w, "  To       %s\n", o.to)
	fmt.Fprintf(&w, "  Delay    %v, jitter %v (each way: %v to %v)\n", o.delay, o.jitter, o.delay-o.jitter, o.delay+o.jitter)
	fmt.Fprintf(&w, "  Loss     %s (each way)\n", formatPercent(o.loss))
	fmt.Fprintf(&w, "  Seed     %d\n\n", o.seed)
	fmt.Fprintf(&w, "Point the game at %s instead of %s. Press Ctrl-C to stop.\n", listen, o.to)
	return w.String()
}

// runNetem is `open-net netem`; args are those after "netem". It returns the exit status.
func runNetem(args []string) int {
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, stopSignals()...)
	defer signal.Stop(stop)
	return runNetemWith(args, os.Stdout, os.Stderr, stop)
}

// runNetemWith is runNetem with its outputs given, for tests: it runs until a value arrives on stop or a listener fails,
// prints what it passed and dropped, and returns the exit status.
func runNetemWith(args []string, stdout, stderr io.Writer, stop <-chan os.Signal) int {
	o, err := parseNetemFlags(args, stderr)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		fmt.Fprintf(stderr, "open-net netem: %v\n", err)
		return 2
	}
	p, err := startNetem(o)
	if err != nil {
		fmt.Fprintf(stderr, "open-net netem: %v\n", err)
		return 1
	}
	fmt.Fprint(stdout, renderNetemBanner(o, p.Addr().String()))
	var runErr error
	select {
	case <-stop:
	case runErr = <-p.Err():
	}
	p.Close()
	fmt.Fprintf(stdout, "\nTo %s: %s.\nTo the game: %s.\n", o.to, &p.toTarget, &p.toGame)
	if n := p.refused.Load(); n > 0 {
		fmt.Fprintf(stdout, "Dropped %d datagrams from game sockets that got no session (the limit is %d, or no socket towards %s could be made).\n", n, netemMaxSessions, o.to)
	}
	if runErr != nil {
		fmt.Fprintf(stderr, "open-net netem: %v\n", runErr)
		return 1
	}
	return 0
}
