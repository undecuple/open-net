package main

import (
	"bytes"
	"errors"
	"flag"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestParseDevFlags(t *testing.T) {
	var out bytes.Buffer
	o, err := parseDevFlags(nil, &out)
	if err != nil || o != (devOptions{port: 36100}) {
		t.Fatalf("defaults: %+v, %v", o, err)
	}
	o, err = parseDevFlags([]string{"-port", "40000", "-lan", "-relay-force", "-ignore-env"}, &out)
	if err != nil || o != (devOptions{port: 40000, lan: true, relayForce: true, ignoreEnv: true}) {
		t.Fatalf("all flags: %+v, %v", o, err)
	}
	for _, args := range [][]string{
		{"-port", "0"},
		{"-port", "65535"}, // the status page needs port+1, and a few retries
		{"-port", "x"},
		{"-nope"},
		{"extra"},
	} {
		if _, err := parseDevFlags(args, &out); err == nil {
			t.Errorf("%v: no error", args)
		}
	}
	if _, err := parseDevFlags([]string{"-h"}, &out); !errors.Is(err, flag.ErrHelp) {
		t.Fatalf("-h: %v", err)
	}
	if !strings.Contains(out.String(), "usage: open-net dev") {
		t.Fatalf("usage text: %q", out.String())
	}
}

func TestChoosePort(t *testing.T) {
	busy := errors.New("address already in use")
	var tried []int
	got, err := choosePort(36100, func(p int) error {
		tried = append(tried, p)
		if p < 36103 {
			return busy
		}
		return nil
	})
	if err != nil || got != 36103 || len(tried) != 4 {
		t.Fatalf("got %d, %v, tried %v; want 36103 after 4 tries", got, err, tried)
	}

	tried = nil
	_, err = choosePort(36100, func(p int) error { tried = append(tried, p); return busy })
	if err == nil || !errors.Is(err, busy) || !strings.Contains(err.Error(), "36100 to 36110") {
		t.Fatalf("all busy: %v", err)
	}
	if len(tried) != 11 || tried[0] != 36100 || tried[10] != 36110 { // the port asked for and the next ten
		t.Fatalf("tried %v", tried)
	}
}

// TestListenDevSkipsBusyPorts: a held game port, or a held status port, moves both to the next free pair.
func TestListenDevSkipsBusyPorts(t *testing.T) {
	hold, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer hold.Close()
	base := hold.Addr().(*net.TCPAddr).Port
	if base > devMaxPort {
		t.Skip("port too high to test")
	}
	l, err := listenDev(devLoopback, base)
	if err != nil {
		t.Skipf("no free pair after the held port: %v", err)
	}
	defer l.close()
	if l.port == base {
		t.Fatalf("took the held port %d", base)
	}
	if got := l.http.Addr().(*net.TCPAddr).Port; got != l.port+1 {
		t.Fatalf("status port %d, game port %d", got, l.port)
	}
	if ip := l.http.Addr().(*net.TCPAddr).IP; !ip.IsLoopback() {
		t.Fatalf("status page on %v, not loopback", ip)
	}
}

func TestProdEnv(t *testing.T) {
	got := prodEnv([]string{"PATH=/usr/bin", "OPEN_NET_HTTP_TOKEN=hunter2", "PSNR_SERVER=127.0.0.1:36100", "OPEN_NET_ADDR=:36100", "XOPEN_NET_X=1"})
	if strings.Join(got, ",") != "OPEN_NET_ADDR,OPEN_NET_HTTP_TOKEN" {
		t.Fatalf("got %v", got)
	}
	if got := prodEnv([]string{"PATH=/usr/bin", "PSNR_SERVER=127.0.0.1:36100", "PSNR_TITLE=DEVL00001_00"}); len(got) != 0 {
		t.Fatalf("the game's own PSNR_ variables are not settings: %v", got)
	}
}

func TestDevRefusesProductionEnv(t *testing.T) {
	var out, errOut bytes.Buffer
	code := runDevWith([]string{"-port", "40000"}, []string{"OPEN_NET_HTTP_TOKEN=hunter2"}, &out, &errOut, make(chan os.Signal))
	if code != 2 {
		t.Fatalf("exit %d, want 2", code)
	}
	msg := errOut.String()
	if !strings.Contains(msg, "OPEN_NET_HTTP_TOKEN") || !strings.Contains(msg, "-ignore-env") {
		t.Fatalf("message: %q", msg)
	}
	if strings.Contains(msg, "hunter2") || out.Len() != 0 {
		t.Fatalf("the value leaked or something started: %q, %q", msg, out.String())
	}
}

func TestRenderDevBanner(t *testing.T) {
	got := renderDevBanner(devBanner{Port: 36100, StatusPort: 36101})
	for _, want := range []string{
		"Server       127.0.0.1:36100 (TCP and UDP)",
		"Status page  http://127.0.0.1:36101/",
		"  PSNR_SERVER=127.0.0.1:36100\n",
		"  PSNR_TITLE=DEVL00001_00\n",
		"PSNR_SERVER=127.0.0.1:36100 PSNR_TITLE=DEVL00001_00 ./your-game",
		"PSNR_SERVER=127.0.0.1:36100 PSNR_TITLE=DEVL00001_00 PSNR_ROOM=CODE ./your-game",
		"Replace CODE with it",
		"docs/dev-server.md",
		"Ctrl-C",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("banner lacks %q:\n%s", want, got)
		}
	}
	// Every example line must paste into a POSIX shell as it is: no <placeholder>, which the shell reads as a redirection.
	for _, b := range []string{got, renderDevBanner(devBanner{Port: 36102, StatusPort: 36103, LAN: true})} {
		if strings.ContainsAny(b, "<>") {
			t.Errorf("banner has a < or > placeholder:\n%s", b)
		}
	}
	if strings.Contains(got, "WARNING") || strings.Contains(got, "forced") {
		t.Errorf("plain banner has the -lan warning or the forced relay note:\n%s", got)
	}

	lan := renderDevBanner(devBanner{Port: 36102, StatusPort: 36103, LAN: true, RelayForce: true})
	for _, want := range []string{"WARNING: -lan", "Anyone on your network", "not a public server", "LAN address with port 36102", "forced"} {
		if !strings.Contains(lan, want) {
			t.Errorf("-lan banner lacks %q:\n%s", want, lan)
		}
	}
}

// TestDevBannerSaysWhichGamesReadACode: only the pair and room kits' environment helpers read an invite code from
// PSNR_ROOM; the core client's psnr_env_room64 and the desktop app's Play take a room number there. The banner's join
// line must say whom the code form is for and give the number form too, on the plain and the -lan banner.
func TestDevBannerSaysWhichGamesReadACode(t *testing.T) {
	for _, b := range []devBanner{{Port: 36100, StatusPort: 36101}, {Port: 36102, StatusPort: 36103, LAN: true}} {
		got := renderDevBanner(b)
		join := strings.Index(got, "PSNR_ROOM=CODE")
		if join < 0 {
			t.Fatalf("banner has no PSNR_ROOM=CODE join line:\n%s", got)
		}
		if !strings.Contains(got[:join], "pair or room kit") {
			t.Errorf("banner does not say, before the join line, that the room code is for a game on the pair or room kit:\n%s", got)
		}
		for _, want := range []string{"psnr_env_room64", "room number", "PSNR_ROOM=ROOM"} {
			if !strings.Contains(got, want) {
				t.Errorf("banner does not give the room-number form for the core client (lacks %q):\n%s", want, got)
			}
		}
	}
}

// TestDevServerRuns starts the whole subcommand on loopback: the banner, a development title accepted, the status page
// without a token, and a clean stop. -ignore-env lets it start although a production setting is in the environment.
func TestDevServerRuns(t *testing.T) {
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	base := probe.Addr().(*net.TCPAddr).Port
	probe.Close()
	if base > devMaxPort {
		t.Skip("port too high to test")
	}

	var out, errOut syncBuf
	stop := make(chan os.Signal, 1)
	done := make(chan int, 1)
	go func() {
		done <- runDevWith([]string{"-port", strconv.Itoa(base), "-ignore-env"}, []string{"OPEN_NET_HTTP_TOKEN=x"}, &out, &errOut, stop)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(out.String(), "Ctrl-C") {
		select {
		case code := <-done:
			t.Fatalf("exit %d before the banner: %s", code, errOut.String())
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("no banner: %q", out.String())
		}
		time.Sleep(10 * time.Millisecond)
	}

	const mark = "  PSNR_SERVER="
	i := strings.Index(out.String(), mark)
	if i < 0 {
		t.Fatalf("no PSNR_SERVER line: %q", out.String())
	}
	addr, _, _ := strings.Cut(out.String()[i+len(mark):], "\n")
	_, portText, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatalf("address %q: %v", addr, err)
	}
	port, _ := strconv.Atoi(portText)

	if rt, _ := helloReply(t, addr, "DEVL00001_00", "alice"); rt != msgHelloAck {
		t.Fatalf("dev title: got 0x%02X, want HELLO_ACK", rt)
	}
	resp, err := http.Get("http://" + net.JoinHostPort(devLoopback, strconv.Itoa(port+1)) + "/api/stats")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status page without a token: %d", resp.StatusCode)
	}

	stop <- os.Interrupt
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("exit %d: %s", code, errOut.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("did not stop")
	}
}
