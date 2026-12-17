package main

import (
	"encoding/json"
	"net"
	"testing"
)

func TestIsDevTitle(t *testing.T) {
	for _, c := range []struct {
		id   string
		want bool
	}{
		{"DEVL00001_00", true},
		{"DEVL99999_00", true},
		{"DEVL00001_01", false}, // only _00
		{"DEVL0001_00", false},  // four digits
		{"DEVL000001_00", false},
		{"DEVLABCDE_00", false},
		{"devl00001_00", false}, // the prefix is upper case
		{"NPWR00001_00", false},
		{"", false},
	} {
		if got := isDevTitle(c.id); got != c.want {
			t.Errorf("isDevTitle(%q) = %t, want %t", c.id, got, c.want)
		}
	}
}

// helloReply sends HELLO for commID on a new connection and returns the reply type and, for an ERROR, its code.
func helloReply(t *testing.T, addr, commID, onlineID string) (byte, uint32) {
	t.Helper()
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	c := &tc{t: t, conn: conn}
	w := &writer{}
	w.str(commID, 12)
	w.str(onlineID, 16)
	w.u16(3658)
	rt, r := c.call(msgHello, w.b)
	if rt == msgError {
		return rt, r.u32()
	}
	return rt, 0
}

func TestDevTitleRefusedWithoutFlag(t *testing.T) {
	_, addr := startServer(t)
	rt, code := helloReply(t, addr, "DEVL00001_00", "alice")
	if rt != msgError || code != errBadRequest {
		t.Fatalf("got type 0x%02X code %d, want ERROR %d", rt, code, errBadRequest)
	}
	// An ordinary title is not affected, on the same server.
	if rt, _ := helloReply(t, addr, "NPWR00001_00", "bob"); rt != msgHelloAck {
		t.Fatalf("ordinary title: got 0x%02X", rt)
	}
}

func TestDevTitleAcceptedWithFlag(t *testing.T) {
	s, addr := startServer(t)
	s.devTitles = true
	if rt, _ := helloReply(t, addr, "DEVL00001_00", "alice"); rt != msgHelloAck {
		t.Fatalf("got 0x%02X, want HELLO_ACK", rt)
	}
	// The reserved prefix stays strict: a malformed title is refused even with the flag.
	for _, id := range []string{"DEVL1", "DEVL00001_01", "DEVLXXXXX_00"} {
		if rt, code := helloReply(t, addr, id, "bob"); rt != msgError || code != errBadRequest {
			t.Errorf("%q: got type 0x%02X code %d, want ERROR %d", id, rt, code, errBadRequest)
		}
	}
}

func TestDevTitleMarkedInStats(t *testing.T) {
	s, addr := startServer(t)
	s.devTitles = true
	a := dial(t, addr, "DEVL00001_00", "alice", 3658)
	b := dial(t, addr, "NPWR00001_00", "bob", 3659)
	for _, c := range []*tc{a, b} {
		w := &writer{}
		w.u8(2)
		w.u32(0)
		w.blob(nil)
		w.blob(nil)
		w.blob(nil)
		if rt, _ := c.call(msgCreateRoom, w.b); rt != msgRoomJoined {
			t.Fatalf("create: 0x%02X", rt)
		}
	}
	st := s.snapshot()
	dev := map[string]bool{}
	for _, r := range st.Rooms {
		dev[r.Title] = r.Dev
	}
	if len(dev) != 2 || !dev["DEVL00001_00"] || dev["NPWR00001_00"] {
		t.Fatalf("dev marks by title: %v", dev)
	}
	b2, err := json.Marshal(st.Rooms)
	if err != nil {
		t.Fatal(err)
	}
	var back []map[string]any
	if err := json.Unmarshal(b2, &back); err != nil {
		t.Fatal(err)
	}
	marked := 0
	for _, r := range back {
		if r["dev"] == true {
			marked++
			if r["title"] != "DEVL00001_00" {
				t.Fatalf("dev on %v", r["title"])
			}
		}
	}
	if marked != 1 {
		t.Fatalf("%d rooms marked dev in %s", marked, b2)
	}
}
