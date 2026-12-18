package main

import (
	"bytes"
	"encoding/binary"
	"io"
	"net"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Tests for `open-net-app check HOST:PORT` against a fake server that speaks just enough of the game protocol: HELLO and
// SEARCH_ROOMS. TestRun covers the usage errors and a refused connection; these cover what a person sees when the server
// answers, and when it answers badly or not at all.

type fakeServer struct {
	addr   string
	hellos chan hello
}

type hello struct {
	commID, onlineID string
}

// fakeCheckServer serves one connection. flags is the HELLO_ACK flag byte. When helloError is set HELLO is answered with
// ERROR 8; when dropAfterHello is set the connection is closed after the HELLO_ACK; when silent is set nothing is
// answered at all; a true in searchError answers SEARCH_ROOMS with ERROR 6 and keeps the connection.
func fakeCheckServer(t *testing.T, flags byte, helloError, dropAfterHello, silent bool, searchError ...bool) *fakeServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &fakeServer{addr: ln.Addr().String(), hellos: make(chan hello, 1)}
	t.Cleanup(func() { ln.Close() })
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		reply := func(typ byte, p []byte) {
			var h [3]byte
			h[0] = typ
			binary.BigEndian.PutUint16(h[1:], uint16(len(p)))
			conn.Write(append(h[:], p...))
		}
		for {
			var h [3]byte
			if _, err := io.ReadFull(conn, h[:]); err != nil {
				return
			}
			p := make([]byte, binary.BigEndian.Uint16(h[1:]))
			if _, err := io.ReadFull(conn, p); err != nil {
				return
			}
			if silent || len(p) < 4 {
				continue
			}
			req := p[:4]
			switch h[0] {
			case 0x01: // HELLO: commID [12] onlineID [16] port u16
				s.hellos <- hello{strings.TrimRight(string(p[4:16]), "\x00"), strings.TrimRight(string(p[16:32]), "\x00")}
				if helloError {
					reply(0x8F, append(append([]byte{}, req...), 0, 0, 0, 8))
					continue
				}
				ack := append(append([]byte{}, req...), 0, 0, 0, 1, 203, 0, 113, 9, 0, 0, 0, 2, flags)
				reply(0x81, ack)
				if dropAfterHello {
					return
				}
			case 0x11: // SEARCH_ROOMS: an empty list
				if len(searchError) > 0 && searchError[0] {
					reply(0x8F, append(append([]byte{}, req...), 0, 0, 0, 6))
					continue
				}
				reply(0x91, append(append([]byte{}, req...), 0, 0, 0, 0))
			}
		}
	}()
	return s
}

func runCheck(args ...string) (int, string, string) {
	var out, errs bytes.Buffer
	code := run(append([]string{"check"}, args...), &out, &errs)
	return code, out.String(), errs.String()
}

func TestCheckAgainstAServer(t *testing.T) {
	for _, c := range []struct {
		flags    byte
		features string
	}{
		{0x03, "features  relay on, invite-only rooms on (flags 0x03)"},
		{0x01, "features  relay on, invite-only rooms off (flags 0x01)"},
		{0x02, "features  relay off, invite-only rooms on (flags 0x02)"},
		{0x00, "features  relay off, invite-only rooms off (flags 0x00)"},
	} {
		s := fakeCheckServer(t, c.flags, false, false, false)
		code, out, errs := runCheck("-timeout", "5s", s.addr)
		if code != 0 || errs != "" {
			t.Fatalf("flags %#x: code %d stdout %q stderr %q", c.flags, code, out, errs)
		}
		lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
		if len(lines) != 6 || !strings.HasPrefix(lines[0], "connect   "+s.addr+" in ") || !strings.HasPrefix(lines[1], "hello     accepted as check-") ||
			!strings.Contains(lines[1], "the server sees this machine as 203.0.113.9") || lines[2] != c.features ||
			!strings.HasPrefix(lines[3], "version   not reported") || !strings.HasPrefix(lines[4], "rtt       ") || lines[5] != "OK" {
			t.Fatalf("flags %#x: output\n%s", c.flags, out)
		}
		h := <-s.hellos
		if h.commID != checkTitle || !regexp.MustCompile(`^check-[0-9a-f]{10}$`).MatchString(h.onlineID) || len(h.onlineID) > 16 {
			t.Fatalf("HELLO said %+v", h)
		}
		if !strings.Contains(lines[1], h.onlineID) {
			t.Fatalf("the output names another player than the HELLO did: %q vs %q", lines[1], h.onlineID)
		}
	}
}

func TestCheckReportsAFailureAndExitsOne(t *testing.T) {
	for name, s := range map[string]*fakeServer{
		"an error to HELLO":      fakeCheckServer(t, 0, true, false, false),
		"a drop after HELLO":     fakeCheckServer(t, 3, false, true, false),
		"an error to the search": fakeCheckServer(t, 3, false, false, false, true),
		"no answer at all":       fakeCheckServer(t, 0, false, false, true),
	} {
		start := time.Now()
		code, out, _ := runCheck("-timeout", "400ms", s.addr)
		if code != 1 || !strings.Contains(out, "FAIL ") || strings.Contains(out, "\nOK") {
			t.Fatalf("%s: code %d stdout %q", name, code, out)
		}
		if time.Since(start) > 4*time.Second {
			t.Fatalf("%s: took %v with a 400 ms timeout", name, time.Since(start))
		}
		if name == "a drop after HELLO" && !strings.Contains(out, "hello     accepted") {
			t.Fatalf("%s: the steps that worked were not shown: %q", name, out)
		}
	}
}

func TestCheckUsage(t *testing.T) {
	for _, args := range [][]string{{}, {"a:1", "b:2"}, {"-timeout", "soon", "a:1"}, {"-nosuchflag", "a:1"}} {
		code, out, _ := runCheck(args...)
		if code != 2 || out != "" {
			t.Fatalf("check %q: code %d stdout %q, want 2 and nothing", args, code, out)
		}
	}
}

func TestCheckHelpers(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 50; i++ {
		n, err := throwawayName()
		if err != nil || len(n) != 16 || !regexp.MustCompile(`^check-[0-9a-f]{10}$`).MatchString(n) {
			t.Fatalf("throwawayName: %q, %v", n, err)
		}
		seen[n] = true
	}
	if len(seen) < 49 {
		t.Fatalf("50 names gave only %d different ones", len(seen))
	}
	for d, want := range map[time.Duration]string{0: "0.0 ms", 1500 * time.Microsecond: "1.5 ms", 2 * time.Second: "2000.0 ms", 49 * time.Microsecond: "0.0 ms", 51 * time.Microsecond: "0.1 ms"} {
		if got := ms(d); got != want {
			t.Fatalf("ms(%v) = %q, want %q", d, got, want)
		}
	}
	if onOff(true) != "on" || onOff(false) != "off" {
		t.Fatal("onOff")
	}
}
