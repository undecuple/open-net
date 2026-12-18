// psnr: a stand-in for PSN's matchmaking and leaderboard services, for
// statically recompiled PS3 titles. The runtime's sceNp modules talk to it
// over the protocol in docs/api.md; peers then talk to each other directly.
// See docs/architecture.md.
package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"github.com/sp00nznet/psnr/server/store"
)

var version = "0.18.1"

func main() {
	if len(os.Args) > 1 && os.Args[1] == "dev" { // open-net dev: a throwaway server for game developers (dev.go)
		os.Exit(runDev(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "init" { // open-net init: write a settings file and a unit or compose snippet (initcmd.go)
		os.Exit(runInit(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "host" { // open-net host: a friends-only server and its join link (hostcmd.go)
		os.Exit(runHost(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "pass" { // open-net pass: a pass for a friend of a friends-only server (hostcmd.go)
		os.Exit(runPass(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "netem" { // open-net netem: a bad-network UDP proxy for local testing (netem.go)
		os.Exit(runNetem(os.Args[2:]))
	}
	var bad error
	num := func(name string, def int, usage string) *int {
		n, err := envInt(name, def)
		if err != nil {
			bad = err
		}
		return flag.Int(name, n, usage)
	}
	toggle := func(name string, def bool, usage string) *bool {
		v, err := envBool(name, def)
		if err != nil {
			bad = err
		}
		return flag.Bool(name, v, usage)
	}
	addr := flag.String("addr", envStr("addr", ":36100"), "TCP and UDP address for game clients")
	tcpAddr := flag.String("tcp-addr", envStr("tcp-addr", ""), "TCP address for game clients (default: -addr)")
	udpAddr := flag.String("udp-addr", envStr("udp-addr", ""), "UDP address for game clients (default: -addr)")
	xliveAddr := flag.String("xlive", envStr("xlive", ""), "TCP address of the optional xlive session listener for Xbox 360 recomps (36000 is the port of the protocol, for example :36000), off unless set; xlive sessions count as rooms and its connections in the connection limits (see docs/xlive.md)")
	httpAddr := flag.String("http", envStr("http", ""), "HTTP status page, /api/stats, /api/rooms (with -public-rooms), /metrics (with -metrics) and /healthz, off unless set (for example 127.0.0.1:36101)")
	adminAddr := flag.String("admin", envStr("admin", ""), "EXPERIMENTAL admin API on this address, off unless set; needs -admin-read-token-file, and an address that is not loopback also needs -admin-tls-cert and -admin-tls-key (see docs/admin-api.md)")
	adminRead := flag.String("admin-read-token-file", envStr("admin-read-token-file", ""), "file holding the admin read token (at least 32 characters, mode 0600); read again on SIGHUP")
	adminWrite := flag.String("admin-write-token-file", envStr("admin-write-token-file", ""), "separate token file for admin actions (at least 32 characters, mode 0600); needs -admin-ban-file; read again on SIGHUP")
	adminBan := flag.String("admin-ban-file", envStr("admin-ban-file", ""), "persistent admin ban file (mode 0600); needs -admin-write-token-file; read again on SIGHUP")
	adminCert := flag.String("admin-tls-cert", envStr("admin-tls-cert", ""), "certificate file for the admin listener (TLS 1.2 or newer)")
	adminKey := flag.String("admin-tls-key", envStr("admin-tls-key", ""), "private key file for the admin listener")
	httpAddrFile := flag.String("http-addr-file", envStr("http-addr-file", ""), "after the -http listener binds, write the address it bound (host:port) to this file (mode 0600, written whole or not at all, removed at stop); for a program that starts the server with -http 127.0.0.1:0 and needs the port; the folder must not be writable by group or others")
	httpToken := flag.String("http-token", "", "require this token (Authorization: Bearer, or ?token=) on the status page; required outside loopback")
	publicRooms := toggle("public-rooms", false, "serve public rooms and their member online IDs without a token at /api/rooms (needs -http)")
	metrics := toggle("metrics", false, "serve /metrics in the Prometheus text format on the -http listener, behind -http-token like /api/stats; aggregate counts only, no names, addresses, rooms or tokens (needs -http)")
	maxRooms := num("max-rooms", 1000, "room limit across all titles")
	roomsPerAddr := num("max-rooms-per-addr", defaultRoomsPerAddr, "open rooms (and xlive sessions) the players of one address may have created; an IPv6 address counts as its /64 (0 for no limit)")
	playerRooms := num("max-player-rooms", 8, "rooms one player may be in at once (0 for no limit)")
	roomMembers := num("max-room-members", defaultMaxRoomMembers, "the largest room, 2 to 255 members including the owner: a CREATE_ROOM or xlive REGISTER that asks for more gets a room of this size (each member links to every other, so relay use grows with the square of it)")
	relayIdle := num("relay-idle", int(defaultRelayIdle/time.Second), "close a relay stream after this many seconds with no bytes in either direction (0 for never; needs -relay)")
	maxConns := num("max-conns", defaultMaxConns, "open TCP connections in total, players and relay legs (0 for no limit)")
	scoresPerAddr := num("max-scores-per-addr", defaultScoresPerAddr, "leaderboard entries the players of one address (an IPv6 address counts as its /64) may add, counted from the server's start; while it is set they may also start the boards of at most 64 titles. Past either, a new entry gets ERROR 6 (0 for no limit on both)")
	scoresPerName := num("max-scores-per-name", defaultScoresPerName, "leaderboard entries one online ID may hold across every board of every title; refused with ERROR 6 (0 for no limit)")
	perAddr := num("max-conns-per-addr", 32, "open connections per remote address; an IPv6 address counts as its /64 (0 for no limit)")
	reqRate := num("max-req-rate", 200, "requests per second per connection before it is closed (0 for no limit)")
	udpRate := flag.String("max-udp-rate", "1000", "UDP datagrams per second per source (IPv4 address or IPv6 /64), with the same burst allowance (0 for no limit)")
	verbose := toggle("v", false, "same as -log-level debug")
	logLevel := flag.String("log-level", envStr("log-level", "info"), "log level: debug (room events), info, warn or error")
	logFormat := flag.String("log-format", envStr("log-format", "text"), "log format: text or json")
	logFile := flag.String("log-file", envStr("log-file", ""), "also append the log to this file (mode 0600)")
	trustedList := flag.String("trusted-proxies", envStr("trusted-proxies", ""), "comma-separated CIDRs or addresses of reverse proxies allowed to name the real client (empty: none)")
	trustCFConnectingIP := toggle("trust-cf-connecting-ip", false, "prefer CF-Connecting-IP from a trusted proxy for status-page logs (has no effect without -trusted-proxies)")
	proxyProto := toggle("proxy-protocol", false, "require a PROXY protocol v1/v2 header on the game TCP port from a trusted proxy (needs -trusted-proxies)")
	udpAny := toggle("udp-any-source", false, "accept UDP probes and relay packets from an address other than the player's TCP address (for players whose UDP leaves from another address, such as some multi-WAN or carrier NAT setups; weakens the check against spoofed or stolen-token probes)")
	relay := toggle("relay", false, "carry traffic between players who can't reach each other directly (uses this server's bandwidth)")
	relayRate := num("relay-rate", defaultRelayRate, "with -relay, bytes per second each way through one relay stream, and through the relay from one player's datagrams; a burst of one second's worth, then a stream waits and a datagram is dropped (0 for no limit)")
	relayRateTotal := num("relay-rate-total", 0, "with -relay, bytes per second through the relay in total, streams and datagrams together, with the same burst (0 for no limit)")
	relayRateRoom := num("relay-rate-room", 0, "with -relay, bytes per second through the relay for one room, all its streams and datagrams together, with the same burst, charged before -relay-rate-total so one room cannot take the whole relay (0 for no limit)")
	relayForce := toggle("relay-force", false, "send every stream through the relay, whether or not the players could connect directly (for testing the relay from one network; needs -relay; uses this server's bandwidth)")
	devTitles := toggle("dev-titles", false, "accept development titles (DEVL, five digits, _00, such as DEVL00001_00) in HELLO, for a server that game developers test against; off by default, when HELLO with one is refused with ERROR 1 (open-net dev turns it on; see docs/dev-server.md)")
	lanPublic := flag.String("lan-public-addr", "", "IPv4 address to give players outside the LAN as the address of players who connected over a private, CGNAT or link-local address (the host must forward each such player's P2P port to them; off unless set)")
	discover := toggle("discover", false, "answer LAN discovery broadcasts on the game UDP port, from private-network senders only (off by default)")
	passKeyFile := flag.String("pass-key-file", envStr("pass-key-file", ""), "file of public keys (one \"<kid> <base64url key>\" per line, mode 0600) that sign-in passes are checked against; read again on SIGHUP")
	passIssuer := flag.String("pass-issuer", envStr("pass-issuer", ""), "the issuer name a pass must carry (needs -pass-key-file)")
	passAudience := flag.String("pass-audience", envStr("pass-audience", ""), "the audience a pass must carry, so a pass for another server is refused (needs -pass-key-file)")
	requirePass := flag.String("require-pass", envStr("require-pass", ""), "what needs a pass, a comma list: relay (the relay carries traffic only for players who signed in) and connect (nothing but AUTH, HEARTBEAT and GET_CAPS works until a pass with scope connect is accepted); needs -pass-key-file")
	passRevoked := flag.String("pass-revoked-file", envStr("pass-revoked-file", ""), "file of accounts to refuse, one github:<number> or discord:<number> per line (mode 0600); read again on SIGHUP")
	passPerSub := num("pass-max-conns-per-sub", 2, "connections one signed-in account may hold (0 for no limit)")
	passUnauth := num("pass-max-unauth-conns", defaultMaxUnauth, "with -require-pass connect: connections that have not signed in yet, in total (0 for no limit)")
	passUnauthAddr := num("pass-max-unauth-per-addr", defaultMaxUnauthPerAddr, "with -require-pass connect: connections that have not signed in yet per remote address; an IPv6 address counts as its /64 (0 for no limit)")
	noPeer := flag.String("no-peer-titles", "", "comma-separated communication IDs of titles that use no peer traffic: for their players the server answers no UDP probe and does not relay or route (they still use rooms and scores; off unless set)")
	titleRulesFile := flag.String("title-rules", envStr("title-rules", ""), "JSON file of per-title rules (version 1, mode 0600, at most 64 KiB and 256 titles); read again on SIGHUP. peer and relay false turn those off for a title (never on); max_rooms, max_room_size and max_player_rooms apply, never above the server's own limits; max_players is shown only, not applied (off unless set)")
	name := flag.String("name", "", "server name shown in LAN discovery, at most 24 printable ASCII bytes (default: none)")
	db := flag.String("db", "off", "score storage: off or memory (both keep scores in memory only), or file:PATH (scores kept in that JSON file across restarts, PATH absolute)")
	dbFile := flag.String("db-file", "", "read the -db setting from this file instead (it may hold a password)")
	medius := toggle("medius", false, "enable Medius compatibility (off by default). No Medius protocol is implemented yet: this opens the -medius-port listener, which closes every connection. See docs/medius-scope.md")
	mediusPort := num("medius-port", defaultMediusPort, "TCP port of the Medius listener (a value other than the default needs -medius)")
	mediusAddr := flag.String("medius-addr", envStr("medius-addr", defaultMediusAddr), "address of the Medius listener: a loopback, private or link-local IP address, or 0.0.0.0 or :: inside a container (a value other than the default needs -medius)")
	mediusWide := toggle("medius-allow-wide", false, "confirm that the Medius listener may bind every interface (-medius-addr 0.0.0.0 or ::), for a container; refused when this computer has an address reachable from outside (needs -medius)")
	replace := toggle("replace", false, "if the game port is already in use by an earlier instance of this server, ask it to stop, wait for the port, then start (Linux only)")
	flag.Parse()
	if bad != nil {
		log.Fatal(bad)
	}
	if *replace && !replaceSupported {
		log.Fatalf("-replace is not supported on %s", runtime.GOOS)
	}
	onCmdLine := map[string]bool{}
	flag.Visit(func(f *flag.Flag) { onCmdLine[f.Name] = true })
	udpRateN, err := parseUDPRate(lookupSetting("max-udp-rate", *udpRate, onCmdLine["max-udp-rate"]))
	if err != nil {
		log.Fatal(err)
	}
	lanSet := lookupSetting("lan-public-addr", *lanPublic, onCmdLine["lan-public-addr"])
	lanPublicIP, err := parseLANPublic(lanSet.val)
	if err != nil {
		log.Fatal(err)
	}
	tokenSet := lookupSetting("http-token", *httpToken, onCmdLine["http-token"])
	statusToken := tokenSet.val
	dbSet := lookupSetting("db", *db, onCmdLine["db"])
	dbFileSet := lookupSetting("db-file", *dbFile, onCmdLine["db-file"])

	level, format, err := parseLogFlags(*logLevel, *logFormat)
	if err != nil {
		log.Fatal(err)
	}
	if *verbose {
		level = slog.LevelDebug
	}
	var out io.Writer = os.Stderr
	if *logFile != "" {
		f, err := os.OpenFile(*logFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			log.Fatal(err)
		}
		out = io.MultiWriter(os.Stderr, f)
	}
	logger := newLogger(out, level, format)
	logEnvNotices(logger)
	fatal := func(err error) {
		logger.Error("fatal", "err", err)
		os.Exit(1)
	}

	if *publicRooms && *httpAddr == "" {
		fatal(errors.New("-public-rooms needs -http"))
	}
	if *metrics && *httpAddr == "" {
		fatal(errors.New("-metrics needs -http"))
	}
	*httpAddr, err = checkedStatusAddr(*httpAddr, statusToken)
	if err != nil {
		fatal(err)
	}
	if *httpAddrFile != "" {
		if *httpAddr == "" {
			fatal(errAddrFileNeedsHTTP)
		}
		if err := checkAddrFileDir("-http-addr-file", *httpAddrFile); err != nil {
			fatal(err)
		}
	}
	if *scoresPerAddr < 0 || *scoresPerName < 0 {
		fatal(errors.New("-max-scores-per-addr and -max-scores-per-name must not be negative"))
	}
	scores, err := openStore(dbSet, dbFileSet, scoreLimits(*scoresPerAddr, *scoresPerName))
	if err != nil {
		fatal(err)
	}
	saved, _ := scores.(store.Persistent)
	if saved != nil {
		saved.OnSaveError(func(err error) {
			logger.Warn("score save failed; the file keeps its last good copy and the save is tried again", "err", err)
		})
		boards, entries := scoreCounts(scores)
		logger.Info("storage", "backend", scores.Name(), "path", saved.Path(), "boards", boards, "entries", entries, "save_every", store.SaveEvery.String())
	} else {
		logger.Info("storage", "backend", scores.Name())
	}

	s := NewServer(*maxRooms, *verbose)
	s.log = logger
	s.scores = scores
	s.relay = *relay
	if *relayForce && !*relay {
		fatal(errors.New("-relay-force needs -relay"))
	}
	s.relayForce = *relayForce
	s.devTitles = *devTitles
	if s.devTitles {
		logger.Info("-dev-titles: HELLO accepts development titles (DEVL00001_00); leave it off on a public server")
	}
	if *relayIdle < 0 {
		fatal(errors.New("-relay-idle must not be negative"))
	}
	s.relayIdle = time.Duration(*relayIdle) * time.Second
	if err := checkRelayRates(*relayRate, *relayRateTotal, *relayRateRoom); err != nil {
		fatal(err)
	}
	s.setRelayRates(*relayRate, *relayRateTotal)
	s.setRelayRateRoom(*relayRateRoom)
	s.lanPublic = lanPublicIP
	if lanPublicIP != ([4]byte{}) {
		logger.Info("lan public address", "addr", ipString(lanPublicIP))
	}
	if *relayForce {
		logger.Warn("-relay-force: every stream goes through the relay; use it for testing only, it costs this server's bandwidth")
	}
	trusted, err := parseTrusted(*trustedList)
	if err != nil {
		fatal(err)
	}
	if *proxyProto && len(trusted) == 0 {
		fatal(errors.New("-proxy-protocol needs -trusted-proxies: a header is only believed from a listed proxy"))
	}
	if *trustCFConnectingIP && len(trusted) == 0 {
		logger.Warn("-trust-cf-connecting-ip has no effect without -trusted-proxies")
	}
	for _, p := range trusted {
		if p.Bits() == 0 {
			logger.Warn("trusted proxies include every address; any client can claim to be anyone", "prefix", p.String())
		}
	}
	s.trustedProxies, s.proxyProto = trusted, *proxyProto
	s.trustCFConnectingIP = *trustCFConnectingIP
	s.udpAnySource = *udpAny
	passConnect, passRelay, err := parseRequirePass(*requirePass)
	if err != nil {
		fatal(err)
	}
	if *passPerSub < 0 {
		fatal(errors.New("-pass-max-conns-per-sub must not be negative"))
	}
	if *passUnauth < 0 || *passUnauthAddr < 0 {
		fatal(errors.New("-pass-max-unauth-conns and -pass-max-unauth-per-addr must not be negative"))
	}
	if *passKeyFile == "" {
		if passRelay || passConnect || *passIssuer != "" || *passAudience != "" || *passRevoked != "" {
			fatal(errors.New("-require-pass, -pass-issuer, -pass-audience and -pass-revoked-file need -pass-key-file"))
		}
	} else {
		if *passIssuer == "" || *passAudience == "" {
			fatal(errors.New("-pass-key-file needs -pass-issuer and -pass-audience"))
		}
		keys, err := loadPassKeys(*passKeyFile)
		if err != nil {
			fatal(err)
		}
		var revoked map[string]bool
		if *passRevoked != "" {
			if revoked, err = loadPassRevoked(*passRevoked); err != nil {
				fatal(err)
			}
		}
		s.pass.Store(&passConfig{keys: keys, revoked: revoked, issuer: *passIssuer, aud: *passAudience})
		s.requireRelayPass, s.maxPerSub = passRelay, *passPerSub
		s.requireConnectPass, s.maxUnauth, s.maxUnauthPerAddr = passConnect, *passUnauth, *passUnauthAddr
		logger.Info("sign-in passes", "keys", len(keys), "require_relay", passRelay, "require_connect", passConnect, "max_conns_per_account", *passPerSub, "max_unauth_conns", *passUnauth, "max_unauth_per_addr", *passUnauthAddr)
		if passConnect {
			logger.Warn("-require-pass connect: clients without AUTH are refused with ERROR 10")
		}
		if passRelay && !*relay {
			logger.Warn("-require-pass relay does nothing while -relay is off")
		}
		hupPass := make(chan os.Signal, 1)
		signal.Notify(hupPass, syscall.SIGHUP)
		go func() {
			for range hupPass {
				if err := s.reloadPass(*passKeyFile, *passRevoked); err != nil {
					logger.Warn("pass settings reload failed; the previous ones stay in force", "err", err)
				} else {
					logger.Info("pass settings reloaded")
				}
			}
		}()
	}
	noPeerSet := lookupSetting("no-peer-titles", *noPeer, onCmdLine["no-peer-titles"])
	if s.noPeer, err = parseTitleList(noPeerSet.val); err != nil {
		fatal(err)
	}
	if len(s.noPeer) > 0 {
		logger.Info("no-peer-titles", "count", len(s.noPeer))
	}
	if *titleRulesFile != "" {
		rules, err := loadTitleRules(*titleRulesFile)
		if err != nil {
			fatal(err)
		}
		s.titleRules.Store(&titleRulesState{rules: rules})
		logger.Info("title rules", "titles", len(rules.titles), "applied", "peer, relay and room limits", "shown_only", "max_players")
		hupRules := make(chan os.Signal, 1)
		signal.Notify(hupRules, syscall.SIGHUP)
		go func() {
			for range hupRules {
				if err := s.reloadTitleRules(*titleRulesFile); err != nil {
					logger.Warn("title rules reload failed; the previous ones stay in force", "err", err)
				} else {
					logger.Info("title rules reloaded")
				}
			}
		}()
	}
	nameSet := lookupSetting("name", *name, onCmdLine["name"])
	if err := validServerName(nameSet.val); err != nil {
		fatal(err)
	}
	s.discover, s.name = *discover, nameSet.val
	if *udpAny {
		logger.Warn("-udp-any-source: UDP probes and relay packets are accepted from any address that has the right token")
	}
	if err := checkMaxRoomMembers(*roomMembers); err != nil {
		fatal(err)
	}
	s.maxPlayerRooms, s.maxConns, s.maxPerAddr, s.maxReqRate = *playerRooms, *maxConns, *perAddr, *reqRate
	s.maxRoomMembers = *roomMembers
	if *roomsPerAddr < 0 {
		fatal(errors.New("-max-rooms-per-addr must not be negative"))
	}
	s.maxRoomsPerAddr = *roomsPerAddr
	s.maxUDPRate = udpRateN
	med, err := setupMedius(*medius, *mediusAddr, *mediusPort, *mediusWide, logger)
	if err != nil {
		log.Fatal(err)
	}
	tcpA, udpA := listenAddrs(*addr, *tcpAddr, *udpAddr)
	ln, pc, err := listenGame(logger, tcpA, udpA, *replace)
	if err != nil {
		fatal(err)
	}
	s.tcpPort = uint16(ln.Addr().(*net.TCPAddr).Port)
	var xln net.Listener
	if *xliveAddr != "" {
		if xln, err = net.Listen("tcp", *xliveAddr); err != nil {
			ln.Close()
			pc.Close()
			fatal(err)
		}
		logger.Info("xlive listener", "addr", xln.Addr().String())
		if reachable(*xliveAddr) {
			logger.Warn("the xlive listener has no sign-in: anyone who can reach it can register sessions and see the session list, with each host's XNADDR")
		}
	}
	if s.discover {
		logDiscoveryOn(logger, s.name)
	}
	pidPath := writePidFile(logger, portOf(ln.Addr().String()), ln.Addr().String())

	// SIGINT or SIGTERM stops the server; the listeners closing then is not
	// an error. Anything else a serving goroutine returns is fatal.
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, stopSignals()...)
	defer signal.Stop(stop)
	errc := make(chan error, 6)
	go func() { errc <- s.ServeUDP(pc) }()
	logger.Info("started", "version", version, "clients", ln.Addr().String(), "udp", pc.LocalAddr().String(), "relay", *relay)
	if *relay {
		logger.Info("relay rate caps", "per_stream_bytes_per_second", *relayRate, "total_bytes_per_second", *relayRateTotal, "per_room_bytes_per_second", *relayRateRoom)
		go s.runRelaySampler()
	}
	var hs *http.Server
	var addrFileAddr string // what -http-addr-file holds, so the stop removes only that
	if *httpAddr != "" {
		s.httpToken = statusToken
		s.publicRooms = *publicRooms
		s.metrics = *metrics
		s.statsCache = &snapshotCache{ttl: statusSnapshotTTL}
		// Listen before logging, so the line names the port the page really
		// has (with port 0 the system picks it). A listen error stops the
		// server the way a serving error does, as ListenAndServe's did.
		// Bind first, then write -http-addr-file, then serve: the file only ever
		// names a port this process already holds.
		if hl, err := net.Listen("tcp", *httpAddr); err != nil {
			errc <- err
		} else if err := writeAddrFileIfSet(*httpAddrFile, hl.Addr().String()); err != nil {
			hl.Close()
			errc <- err
		} else {
			if *httpAddrFile != "" {
				addrFileAddr = hl.Addr().String()
			}
			logger.Info("status page", "addr", hl.Addr().String(), "token", statusToken != "", "public_rooms", *publicRooms, "metrics", *metrics)
			if *publicRooms && reachable(*httpAddr) {
				logger.Warn("-public-rooms serves /api/rooms without a token: anyone who can reach the status page sees the server version, the client count and the online IDs of public-room members")
			}
			hs = newStatusServer(*httpAddr, s.HTTP())
			go func() { errc <- hs.Serve(hl) }()
		}
	} else {
		logger.Debug("status page off (set -http to turn it on)")
	}
	var as *adminServer
	if *adminAddr != "" {
		as, err = newAdminServer(s, adminConfig{Addr: *adminAddr, ReadTokenFile: *adminRead, TLSCert: *adminCert, TLSKey: *adminKey,
			StatusAddr: *httpAddr, StatusToken: statusToken, WriteTokenFile: *adminWrite, BanFile: *adminBan})
		if err != nil {
			removePidFile(pidPath)
			fatal(err)
		}
		logger.Warn("admin API is experimental", "addr", as.Addr(), "tls", as.tls, "actions_enabled", *adminWrite != "")
		go func() { errc <- as.Serve() }()
		hup := make(chan os.Signal, 1)
		signal.Notify(hup, syscall.SIGHUP)
		defer signal.Stop(hup)
		go func() {
			for range hup {
				if err := as.reload(); err != nil {
					logger.Warn("admin reload failed; the previous settings stay in force", "err", err)
				} else {
					logger.Info("admin settings reloaded")
				}
			}
		}()
	} else if *adminRead != "" || *adminWrite != "" || *adminBan != "" || *adminCert != "" || *adminKey != "" {
		removePidFile(pidPath)
		fatal(errors.New("admin token, ban and TLS files need -admin"))
	}
	if med != nil {
		go func() { errc <- med.Serve() }()
	}
	if xln != nil {
		go func() { errc <- s.ServeXLive(xln) }()
	}
	go func() { errc <- s.Serve(ln) }()
	var serveErr error
	clean := false
	select {
	case serveErr = <-errc:
	case <-stop:
		clean = true
	}
	logger.Info("stopping")
	if clean { // tell the players who asked for notices before closing, for at most stopNoticeWait
		s.stopNotice(stopNoticeWait)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := s.Shutdown(ctx); err != nil {
		logger.Warn("game shutdown deadline", "err", err)
	}
	// A serving goroutine may not have registered its listener before a
	// startup failure, so also close the descriptors opened by main.
	ln.Close()
	pc.Close()
	if xln != nil {
		xln.Close()
	}
	if med != nil {
		med.Shutdown()
	}
	if hs != nil {
		if err := hs.Shutdown(ctx); err != nil {
			hs.Close()
		}
	}
	if as != nil {
		as.Shutdown(ctx)
	}
	if err := scores.Close(); err != nil {
		logger.Error("score save at stop failed; scores since the last save are lost", "err", err)
	} else if saved != nil {
		logger.Info("scores saved", "path", saved.Path())
	}
	removePidFile(pidPath)
	removeAddrFile(*httpAddrFile, addrFileAddr)
	if serveErr != nil {
		fatal(serveErr)
	}
}

// scoreCounts is the number of boards and entries in st, for the log.
func scoreCounts(st store.Store) (boards, entries int) {
	ctx, cancel := storeCtx()
	defer cancel()
	bs, _ := st.Boards(ctx)
	for _, b := range bs {
		entries += b.Entries
	}
	return len(bs), entries
}

// stopSignals are the signals that stop the server: Windows has only Ctrl-C.
func stopSignals() []os.Signal {
	if runtime.GOOS == "windows" {
		return []os.Signal{os.Interrupt}
	}
	return []os.Signal{os.Interrupt, syscall.SIGTERM}
}

// logDiscoveryOn logs that LAN discovery is on. The name goes in as a plain
// string; the log handler quotes and escapes it as its format needs.
func logDiscoveryOn(logger *slog.Logger, name string) {
	logger.Info("lan discovery on", "name", name)
}
