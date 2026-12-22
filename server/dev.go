package main

// `open-net dev`: a one-command local server for game developers. It starts a throwaway server on loopback with the settings a
// developer wants for testing online play on one PC (relay, public rooms, status page without a token, debug log, scores in
// memory, development titles), with no flags to learn and nothing written to disk. See docs/dev-server.md.

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/sp00nznet/psnr/server/store"
)

const (
	devDefaultPort  = 36100
	devPortRetries  = 10 // ports tried after the first one
	devMaxPort      = 65535 - devPortRetries - 1
	devExampleTitle = "DEVL00001_00"
	devLoopback     = "127.0.0.1"
	devAnyAddr      = "0.0.0.0"
)

// devOptions are the flags of `open-net dev`.
type devOptions struct {
	port       int
	lan        bool
	relayForce bool
	ignoreEnv  bool
}

// parseDevFlags reads the arguments after "dev". Usage and errors go to out. flag.ErrHelp is returned for -h.
func parseDevFlags(args []string, out io.Writer) (devOptions, error) {
	var o devOptions
	fs := flag.NewFlagSet("open-net dev", flag.ContinueOnError)
	fs.SetOutput(out)
	fs.Usage = func() {
		fmt.Fprintln(out, "usage: open-net dev [-port N] [-lan] [-relay-force] [-ignore-env]")
		fmt.Fprintln(out, "A throwaway server on this PC for developing online play. See docs/dev-server.md.")
		fs.PrintDefaults()
	}
	fs.IntVar(&o.port, "port", devDefaultPort, "game port, TCP and UDP; the status page uses the next one; if either is busy the next ports are tried")
	fs.BoolVar(&o.lan, "lan", false, "listen on every network interface instead of only this PC, so a second PC on the network can join; anyone on the network can join too")
	fs.BoolVar(&o.relayForce, "relay-force", false, "send every stream through the relay, to test the relay path from one PC")
	fs.BoolVar(&o.ignoreEnv, "ignore-env", false, "start although OPEN_NET_ settings are in the environment (dev mode does not read them)")
	if err := fs.Parse(args); err != nil {
		return o, err
	}
	if fs.NArg() > 0 {
		return o, fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	if o.port < 1 || o.port > devMaxPort {
		return o, fmt.Errorf("-port must be from 1 to %d", devMaxPort)
	}
	return o, nil
}

// prodEnv returns the names, never the values, of the OPEN_NET_ settings in environ (os.Environ form, NAME=value), sorted. A
// server of this kind that is started with a production token or address in its environment is an accident.
func prodEnv(environ []string) []string {
	var names []string
	for _, kv := range environ {
		name, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(name, "OPEN_NET_") {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

// choosePort calls try for start, then for up to devPortRetries ports after it, and returns the first port try accepts. try
// keeps whatever it opened. The error names the range and the last failure.
func choosePort(start int, try func(port int) error) (int, error) {
	var last error
	for p := start; p <= start+devPortRetries; p++ {
		if last = try(p); last == nil {
			return p, nil
		}
	}
	return 0, fmt.Errorf("no free port from %d to %d: %w", start, start+devPortRetries, last)
}

// devListeners are the sockets of one dev server.
type devListeners struct {
	ln   net.Listener   // game TCP
	pc   net.PacketConn // game UDP
	http net.Listener   // status page, always loopback
	port int
}

func (l *devListeners) close() {
	l.ln.Close()
	l.pc.Close()
	l.http.Close()
}

// bindDev opens the game TCP and UDP sockets on host:port and the status page on 127.0.0.1:port+1, or none of them.
func bindDev(host string, port int) (*devListeners, error) {
	game := net.JoinHostPort(host, strconv.Itoa(port))
	ln, err := net.Listen("tcp", game)
	if err != nil {
		return nil, err
	}
	pc, err := net.ListenPacket("udp", game)
	if err != nil {
		ln.Close()
		return nil, err
	}
	hl, err := net.Listen("tcp", net.JoinHostPort(devLoopback, strconv.Itoa(port+1)))
	if err != nil {
		ln.Close()
		pc.Close()
		return nil, err
	}
	return &devListeners{ln: ln, pc: pc, http: hl, port: port}, nil
}

// listenDev binds the first free pair of ports from start.
func listenDev(host string, start int) (*devListeners, error) {
	var l *devListeners
	_, err := choosePort(start, func(p int) error {
		got, err := bindDev(host, p)
		if err != nil {
			return err
		}
		l = got
		return nil
	})
	if err != nil {
		return nil, err
	}
	return l, nil
}

// newDevServer is the server `open-net dev` runs: the settings of docs/dev-server.md and the limits of a normal server.
func newDevServer(o devOptions, logger *slog.Logger) (*Server, error) {
	scores, err := store.Open("memory")
	if err != nil {
		return nil, err
	}
	s := NewServer(1000, false)
	s.log = logger
	s.scores = scores
	s.relay = true
	s.relayForce = o.relayForce
	s.devTitles = true
	s.relayIdle = defaultRelayIdle
	s.setRelayRates(defaultRelayRate, 0)
	s.setRelayRateRoom(0)
	s.maxPlayerRooms, s.maxConns, s.maxPerAddr, s.maxReqRate = 8, defaultMaxConns, 32, 200
	s.maxRoomMembers = defaultMaxRoomMembers
	s.maxUDPRate = defaultUDPRate
	s.publicRooms = true // /api/rooms without a token: the status listener is loopback only
	s.statsCache = &snapshotCache{ttl: statusSnapshotTTL}
	return s, nil
}

// devBanner is what the banner shows.
type devBanner struct {
	Port       int  // the game port in use
	StatusPort int  // the status page port in use
	LAN        bool // -lan
	RelayForce bool // -relay-force
}

// renderDevBanner is the text printed when the server is up.
func renderDevBanner(b devBanner) string {
	var w strings.Builder
	server := net.JoinHostPort(devLoopback, strconv.Itoa(b.Port))
	env := "PSNR_SERVER=" + server + " PSNR_TITLE=" + devExampleTitle
	fmt.Fprintf(&w, "open-net dev: a throwaway server for developing online play. Nothing is saved.\n\n")
	if b.LAN {
		fmt.Fprintf(&w, "WARNING: -lan listens on every network interface. Anyone on your network can reach port %d and join, make rooms\n", b.Port)
		fmt.Fprintf(&w, "and use the relay, and there is no sign-in. Use it on a network you trust. It is not a public server.\n\n")
	}
	fmt.Fprintf(&w, "  Server       %s (TCP and UDP)\n", server)
	fmt.Fprintf(&w, "  Status page  http://%s/ (this PC only, no token)\n\n", net.JoinHostPort(devLoopback, strconv.Itoa(b.StatusPort)))
	fmt.Fprintf(&w, "Set these for the game:\n\n")
	fmt.Fprintf(&w, "  PSNR_SERVER=%s\n", server)
	fmt.Fprintf(&w, "  PSNR_TITLE=%s\n\n", devExampleTitle)
	fmt.Fprintf(&w, "Run the game twice. These lines are for a game on the pair or room kit, whose environment helpers read\n")
	fmt.Fprintf(&w, "a room code from PSNR_ROOM. The first copy hosts and shows a room code:\n\n")
	fmt.Fprintf(&w, "  %s ./your-game\n\n", env)
	fmt.Fprintf(&w, "The second copy joins with that code. Replace CODE with it:\n\n")
	fmt.Fprintf(&w, "  %s PSNR_ROOM=CODE ./your-game\n\n", env)
	fmt.Fprintf(&w, "A game on the core client (psnr_env_room64) reads only a room number from PSNR_ROOM, not a code.\n")
	fmt.Fprintf(&w, "Replace ROOM with the room's number instead:\n\n")
	fmt.Fprintf(&w, "  %s PSNR_ROOM=ROOM ./your-game\n\n", env)
	if b.LAN {
		fmt.Fprintf(&w, "On a second PC, set PSNR_SERVER to this PC's LAN address with port %d.\n\n", b.Port)
	}
	relay := "on"
	if b.RelayForce {
		relay = "on, forced for every stream"
	}
	fmt.Fprintf(&w, "On: relay (%s), public rooms, debug log, development titles (DEVL00001_00 to DEVL99999_00). No sign-in.\n", relay)
	fmt.Fprintf(&w, "More: docs/dev-server.md. Press Ctrl-C to stop.\n")
	return w.String()
}

// runDev is `open-net dev`; args are those after "dev". It returns the exit status.
func runDev(args []string) int {
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, stopSignals()...)
	defer signal.Stop(stop)
	return runDevWith(args, os.Environ(), os.Stdout, os.Stderr, stop)
}

// runDevWith is runDev with its inputs and outputs given, for tests: it serves until a value arrives on stop or a listener
// fails, and returns the exit status.
func runDevWith(args, environ []string, stdout, stderr io.Writer, stop <-chan os.Signal) int {
	o, err := parseDevFlags(args, stderr)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		fmt.Fprintf(stderr, "open-net dev: %v\n", err)
		return 2
	}
	if names := prodEnv(environ); len(names) > 0 && !o.ignoreEnv {
		fmt.Fprintf(stderr, "open-net dev: refusing to start: these settings are in the environment: %s.\n", strings.Join(names, ", "))
		fmt.Fprintf(stderr, "That looks like a production server's settings. dev mode does not read them. Unset them, or add -ignore-env to start anyway.\n")
		return 2
	}
	logger := newLogger(stderr, slog.LevelDebug, "text")
	host := devLoopback
	if o.lan {
		host = devAnyAddr
	}
	l, err := listenDev(host, o.port)
	if err != nil {
		fmt.Fprintf(stderr, "open-net dev: %v\n", err)
		return 1
	}
	if l.port != o.port {
		fmt.Fprintf(stdout, "Port %d is busy: using %d (and %d for the status page).\n", o.port, l.port, l.port+1)
	}
	s, err := newDevServer(o, logger)
	if err != nil {
		l.close()
		fmt.Fprintf(stderr, "open-net dev: %v\n", err)
		return 1
	}
	s.tcpPort = uint16(l.ln.Addr().(*net.TCPAddr).Port)
	errc := make(chan error, 3)
	go func() { errc <- s.ServeUDP(l.pc) }()
	go s.runRelaySampler()
	hs := newStatusServer(l.http.Addr().String(), s.HTTP())
	go func() { errc <- hs.Serve(l.http) }()
	go func() { errc <- s.Serve(l.ln) }()
	logger.Info("started", "version", version, "mode", "dev", "clients", l.ln.Addr().String(), "udp", l.pc.LocalAddr().String(), "lan", o.lan)
	fmt.Fprint(stdout, renderDevBanner(devBanner{Port: l.port, StatusPort: l.port + 1, LAN: o.lan, RelayForce: o.relayForce}))

	var serveErr error
	clean := false
	select {
	case serveErr = <-errc:
	case <-stop:
		clean = true
	}
	logger.Info("stopping")
	if clean {
		s.stopNotice(stopNoticeWait)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := s.Shutdown(ctx); err != nil {
		logger.Warn("game shutdown deadline", "err", err)
	}
	l.close()
	if err := hs.Shutdown(ctx); err != nil {
		hs.Close()
	}
	s.scores.Close()
	if serveErr != nil {
		fmt.Fprintf(stderr, "open-net dev: %v\n", serveErr)
		return 1
	}
	return 0
}
