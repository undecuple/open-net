package main

// `open-net host`: starts a friends-only server from one command and prints the link that adds it in the app. Players need a
// pass from the admin: type "pass" and Enter in the running command for a one-hour pass, or run `open-net pass -key FILE`.
// `open-net pass` makes a pass from a signing key file. Neither reads OPEN_NET_ settings. See docs/public-server.md.

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/sp00nznet/psnr/server/store"
)

// hostOptions are the flags of `open-net host`.
type hostOptions struct {
	public    string // the address in the join link
	port      int    // 0 picks a free port
	listen    string // interface to listen on; empty is every interface
	data      string // dataMemory or a folder
	name      string // label in the join link
	relay     bool
	ignoreEnv bool
}

func parseHostFlags(args []string, out io.Writer) (hostOptions, error) {
	var o hostOptions
	fs := flag.NewFlagSet("open-net host", flag.ContinueOnError)
	fs.SetOutput(out)
	fs.Usage = func() {
		fmt.Fprintln(out, "usage: open-net host [-public HOST] [-port N] [-data memory|FOLDER] [-name LABEL] [-relay] [-listen ADDR] [-ignore-env]")
		fmt.Fprintln(out, "A friends-only server for you and your friends: a pass from you is needed to join. See docs/public-server.md.")
		fs.PrintDefaults()
	}
	fs.StringVar(&o.public, "public", "127.0.0.1", "the host name or IP address friends use to reach this PC (the join link carries it)")
	fs.IntVar(&o.port, "port", hostDefaultPort, "game port, TCP and UDP (0 picks a free one; not with -data, whose key is for one port)")
	fs.StringVar(&o.listen, "listen", "", "interface address to listen on (default: every interface)")
	fs.StringVar(&o.data, "data", dataMemory, "memory (nothing is saved, and passes made earlier stop working), or a folder that keeps the scores and the signing key ("+privateFolderNote+")")
	fs.StringVar(&o.name, "name", "", "a label shown with the server when a friend adds it (optional)")
	fs.BoolVar(&o.relay, "relay", false, "carry traffic between friends who cannot reach each other directly (uses this PC's bandwidth)")
	fs.BoolVar(&o.ignoreEnv, "ignore-env", false, "start although OPEN_NET_ settings are in the environment (host mode does not read them)")
	if err := fs.Parse(args); err != nil {
		return o, err
	}
	if fs.NArg() > 0 {
		return o, fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	var err error
	if o.public, err = checkPublicHost(o.public); err != nil {
		return o, err
	}
	if ip := net.ParseIP(o.public); ip != nil && ip.IsUnspecified() {
		return o, fmt.Errorf("-public %s means every interface of this PC, an address friends cannot dial: give the address or host name they use", o.public)
	}
	if o.listen != "" {
		if bare := strings.TrimSuffix(strings.TrimPrefix(o.listen, "["), "]"); net.ParseIP(bare) != nil {
			o.listen = bare // [::1] as well as ::1
		} else if strings.Contains(o.listen, ":") {
			return o, fmt.Errorf("-listen takes an interface address without a port (the port is -port), such as 127.0.0.1 or ::1, not %q", o.listen)
		}
	}
	if o.port < 0 || o.port > 65535 {
		return o, fmt.Errorf("the port must be a number from 1 to 65535 (or 0 for a free one), not %d", o.port)
	}
	if o.name, err = checkLabel(o.name); err != nil {
		return o, err
	}
	if o.data != dataMemory {
		if !filepath.IsAbs(o.data) {
			return o, fmt.Errorf("the data folder %q must be a full path, or the word memory", o.data)
		}
		o.data = filepath.Clean(o.data)
		if o.port == 0 {
			// The folder's key is for one address and port; a free port would differ at the next start and the key be refused.
			return o, errors.New("-port 0 picks another port at each start, but the key in a -data folder is for one address and port: give a port number with -data")
		}
	}
	return o, nil
}

// prepareHostKey returns the signing key for audience. In memory it is new for this run. In a folder it is read from there if
// the folder has one, and made there if it has none; a folder with a key for another address, or with some of its files
// missing, is refused instead of mended.
func prepareHostKey(dir, audience string) (*signingKey, error) {
	if dir == dataMemory {
		return newSigningKey(audience)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if err := secretDirMode(dir); err != nil {
		return nil, err
	}
	p := filepath.Join(dir, signingName)
	if _, err := os.Lstat(p); err == nil {
		k, err := readSigningKey(p)
		if err != nil {
			return nil, err
		}
		if k.audience != audience || k.issuer != hostIssuer {
			return nil, fmt.Errorf("%s holds the key for another server address; use another -data folder, or move that file away to start with a new key (passes made with the old key stop working)", p)
		}
		return k, nil
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	k, err := newSigningKey(audience)
	if err != nil {
		return nil, err
	}
	if err := writeFiles(dir, []outFile{{name: signingName, body: k.encode(), secret: true}}, false); err != nil {
		return nil, err
	}
	return k, nil
}

// newHostServer is the server `open-net host` runs: the limits of a normal server, connect passes required, nothing else
// turned on (no status page, no development titles, no LAN discovery).
func newHostServer(o hostOptions, k *signingKey, scores store.Store, logger *slog.Logger) *Server {
	s := NewServer(1000, false)
	s.log = logger
	s.scores = scores
	s.relay = o.relay
	s.relayIdle = defaultRelayIdle
	s.setRelayRates(defaultRelayRate, 0)
	s.setRelayRateRoom(0)
	s.maxPlayerRooms, s.maxConns, s.maxPerAddr, s.maxReqRate = 8, defaultMaxConns, 32, 200
	s.maxUDPRate = defaultUDPRate
	s.pass.Store(k.config())
	s.maxPerSub = 2
	s.requireConnectPass = true
	s.maxUnauth, s.maxUnauthPerAddr = defaultMaxUnauth, defaultMaxUnauthPerAddr
	return s
}

// listenHost opens the game's TCP and UDP sockets on listen:port.
func listenHost(listen string, port int) (net.Listener, net.PacketConn, error) {
	return listenTCPAndUDP(net.Listen, net.ListenPacket, listen, port)
}

type (
	listenTCPFunc func(network, address string) (net.Listener, error)
	listenUDPFunc func(network, address string) (net.PacketConn, error)
)

// listenTCPAndUDP opens TCP and UDP on the same port of host. For port 0 it takes a free TCP port and tries the same UDP port,
// a few times. TCP picks the port because Windows reserves blocks of TCP ports: it hands out free UDP ports in a row, so
// ports picked by UDP can all fall in one such block.
func listenTCPAndUDP(listenTCP listenTCPFunc, listenUDP listenUDPFunc, host string, port int) (net.Listener, net.PacketConn, error) {
	var last error
	for try := 0; try < 20; try++ {
		ln, err := listenTCP("tcp", net.JoinHostPort(host, strconv.Itoa(port)))
		if err != nil {
			return nil, nil, err
		}
		p := ln.Addr().(*net.TCPAddr).Port
		pc, err := listenUDP("udp", net.JoinHostPort(host, strconv.Itoa(p)))
		if err == nil {
			return ln, pc, nil
		}
		ln.Close()
		if port != 0 {
			return nil, nil, err
		}
		last = err
	}
	return nil, nil, last
}

// runHost is `open-net host`; args are those after "host". It returns the exit status.
func runHost(args []string) int {
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, stopSignals()...)
	defer signal.Stop(stop)
	ignoreTerminalStops() // `open-net host &`: reading the terminal must not stop the server
	return runHostWith(args, os.Environ(), os.Stdin, os.Stdout, os.Stderr, stop)
}

// runHostWith is runHost with its inputs and outputs given, for tests: it serves until a value arrives on stop or a listener
// fails, and returns the exit status. A line "pass" on stdin prints a new pass on stdout; the pass goes nowhere else.
func runHostWith(args, environ []string, stdin io.Reader, stdout, stderr io.Writer, stop <-chan os.Signal) int {
	o, err := parseHostFlags(args, stderr)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		fmt.Fprintf(stderr, "open-net host: %v\n", err)
		return 2
	}
	if names := prodEnv(environ); len(names) > 0 && !o.ignoreEnv {
		fmt.Fprintf(stderr, "open-net host: refusing to start: these settings are in the environment: %s.\n", strings.Join(names, ", "))
		fmt.Fprintf(stderr, "host mode does not read them. Unset them, or add -ignore-env to start anyway.\n")
		return 2
	}
	ln, pc, err := listenHost(o.listen, o.port)
	if err != nil {
		fmt.Fprintf(stderr, "open-net host: %v\n", err)
		return 1
	}
	port := ln.Addr().(*net.TCPAddr).Port
	k, err := prepareHostKey(o.data, audienceFor(o.public, port))
	if err != nil {
		ln.Close()
		pc.Close()
		fmt.Fprintf(stderr, "open-net host: %v\n", err)
		return 1
	}
	storeSetting := "memory"
	if o.data != dataMemory {
		storeSetting = "file:" + filepath.Join(o.data, "scores.json")
	}
	scores, err := store.Open(storeSetting)
	if err != nil {
		ln.Close()
		pc.Close()
		fmt.Fprintf(stderr, "open-net host: %v\n", err)
		return 1
	}
	logger := newLogger(stderr, slog.LevelInfo, "text")
	s := newHostServer(o, k, scores, logger)
	s.tcpPort = uint16(port)
	errc := make(chan error, 2)
	go func() { errc <- s.ServeUDP(pc) }()
	if o.relay {
		go s.runRelaySampler()
	}
	go func() { errc <- s.Serve(ln) }()
	logger.Info("started", "version", version, "mode", "host", "clients", ln.Addr().String(), "udp", pc.LocalAddr().String(), "relay", o.relay)

	fmt.Fprintf(stdout, "open-net host: a friends-only server. A pass from you is needed to join.\n\n")
	fmt.Fprintf(stdout, "Join link: %s\n\n", joinLink(o.public, port, o.name))
	fmt.Fprintf(stdout, "  Server  %s (TCP and UDP)\n", audienceFor(o.public, port))
	if o.data == dataMemory {
		fmt.Fprintf(stdout, "  Data    memory only: scores and the signing key are gone when this stops\n")
	} else {
		fmt.Fprintf(stdout, "  Data    %s (scores and the signing key; %s)\n", o.data, privateFolderNote)
	}
	if ip := net.ParseIP(o.public); (ip != nil && ip.IsLoopback()) || o.public == "localhost" || strings.HasSuffix(o.public, ".localhost") {
		fmt.Fprintf(stdout, "  The link names this PC only: add -public <your address> so friends can use it.\n")
	}
	fmt.Fprintf(stdout, "\nThe link carries the address and port only. Each friend also needs a pass from you: type pass and press Enter here\n")
	fmt.Fprintf(stdout, "for one that lasts an hour (it is printed on this command's output and never logged). Press Ctrl-C to stop.\n")
	go hostConsole(stdin, stdout, k, o.data)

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
	ln.Close()
	pc.Close()
	if err := scores.Close(); err != nil {
		logger.Error("score save at stop failed; scores since the last save are lost", "err", err)
	}
	if serveErr != nil {
		fmt.Fprintf(stderr, "open-net host: %v\n", serveErr)
		return 1
	}
	return 0
}

// consoleRetry is how long the console waits before reading again after the terminal refused a read.
var consoleRetry = time.Second

// consoleLineMax is the longest line the console keeps; a longer one is skipped.
const consoleLineMax = 4096

// hostConsole answers the lines the admin types: "pass" prints a new pass. A read the terminal refuses because host runs as
// a background job is tried again every consoleRetry, so typing works after `fg`. At the end of the input (nohup, a service,
// a closed pipe) it says that typing is off and how passes can still be made, and returns; the server keeps running.
func hostConsole(stdin io.Reader, stdout io.Writer, k *signingKey, data string) {
	r := bufio.NewReaderSize(stdin, consoleLineMax)
	skipping := false
	for {
		line, err := r.ReadSlice('\n')
		switch {
		case err == bufio.ErrBufferFull:
			skipping = true
			continue
		case err != nil && terminalRefused(err):
			time.Sleep(consoleRetry)
			continue
		}
		if skipping {
			skipping = false
			fmt.Fprintf(stdout, "That line was too long. Type pass to make a pass for a friend, or press Ctrl-C to stop.\n")
		} else {
			switch strings.TrimSpace(string(line)) {
			case "":
			case "pass":
				fmt.Fprint(stdout, passMessage(k, "", time.Now(), time.Hour))
			default:
				fmt.Fprintf(stdout, "Type pass to make a pass for a friend, or press Ctrl-C to stop.\n")
			}
		}
		if err != nil {
			fmt.Fprint(stdout, consoleClosed(err, data))
			return
		}
	}
}

// consoleClosed is what the console says when its input ends: typing is off, and how passes can still be made.
func consoleClosed(err error, data string) string {
	why := "Input closed"
	if err != io.EOF {
		why = fmt.Sprintf("Input closed (%v)", err)
	}
	if data == dataMemory {
		return why + ": typing pass here is off. The signing key is in this process only (-data memory),\n" +
			"so no more passes can be made in this run; restart with -data FOLDER and a port to make them with open-net pass -key.\n" +
			"The server keeps running.\n"
	}
	return fmt.Sprintf("%s: typing pass here is off. Make passes with: open-net pass -key %s\nThe server keeps running.\n", why, filepath.Join(data, signingName))
}

// passMessage makes one pass and the text that shows it. friend is the friend's number, or empty for a new random one.
func passMessage(k *signingKey, friend string, now time.Time, life time.Duration) string {
	var err error
	if friend == "" {
		if friend, err = randomFriend(); err != nil {
			return fmt.Sprintf("could not make a pass: %v\n", err)
		}
	}
	pass, err := k.mintPass(friendSub(friend), now, life)
	if err != nil {
		return fmt.Sprintf("could not make a pass: %v\n", err)
	}
	return fmt.Sprintf("Pass for friend %s, valid until %s (give it to that friend only):\n%s\n", friend, now.Add(life).Format("15:04:05 MST"), pass)
}

// runPass is `open-net pass`: makes a pass from a signing key file made by `open-net init` or `open-net host -data`.
func runPass(args []string) int {
	return runPassWith(args, os.Stdout, os.Stderr)
}

func runPassWith(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("open-net pass", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: open-net pass -key FILE [-friend N] [-minutes M]")
		fmt.Fprintln(stderr, "Makes a sign-in pass for a friend from the signing key file; the pass is printed on stdout and nowhere else.")
		fs.PrintDefaults()
	}
	keyFile := fs.String("key", "", "the signing key file (mode 0600)")
	friend := fs.String("friend", "", "a number for this friend, 1 to 19 digits (default: a random one)")
	minutes := fs.Int("minutes", 60, "how long the pass lasts, 1 to 60")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 || *keyFile == "" {
		fs.Usage()
		return 2
	}
	if *minutes < 1 || *minutes > maxPassLife/60 {
		fmt.Fprintf(stderr, "open-net pass: -minutes must be from 1 to %d\n", maxPassLife/60)
		return 2
	}
	k, err := readSigningKey(*keyFile)
	if err != nil {
		fmt.Fprintf(stderr, "open-net pass: %v\n", err)
		return 1
	}
	friendNo := *friend
	if friendNo == "" {
		if friendNo, err = randomFriend(); err != nil {
			fmt.Fprintf(stderr, "open-net pass: %v\n", err)
			return 1
		}
	}
	now := time.Now()
	pass, err := k.mintPass(friendSub(friendNo), now, time.Duration(*minutes)*time.Minute)
	if err != nil {
		fmt.Fprintf(stderr, "open-net pass: %v\n", err)
		return 2
	}
	fmt.Fprintf(stderr, "Pass for friend %s, valid until %s. open-net host cannot cancel a pass before then. A server set up with\n"+
		"open-net init refuses it sooner if %s is listed in its -pass-revoked-file (OPEN_NET_PASS_REVOKED_FILE).\n",
		friendNo, now.Add(time.Duration(*minutes)*time.Minute).Format("15:04:05 MST"), friendSub(friendNo))
	fmt.Fprintln(stdout, pass)
	return 0
}
