package client

import (
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"testing"
	"testing/synctest"
	"time"
)

func TestHeartbeatSampleAge(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		nc, peer := net.Pipe()
		c := newConn(nc)
		defer c.Close()
		defer peer.Close()
		check := func(want int) {
			t.Helper()
			done := make(chan error, 1)
			go func() { done <- c.Heartbeat(t.Context()) }()
			typ, p, err := readFrame(peer)
			if err != nil || typ != typeHeartbeat || <-done != nil {
				t.Fatalf("heartbeat: type %x, %v", typ, err)
			}
			if want < 0 && len(p) == 4 {
				return
			}
			if len(p) != 6 || int(binary.BigEndian.Uint16(p[4:])) != want {
				t.Errorf("heartbeat body %x, want %d", p[4:], want)
			}
		}
		c.ReportRTT(true)
		check(-1) // no reply timed yet
		c.rtt.note(5 * time.Millisecond)
		time.Sleep(30 * time.Second)
		c.rtt.note(20 * time.Millisecond)
		time.Sleep(30 * time.Second)
		check(5) // exactly 60 seconds still counts
		time.Sleep(time.Millisecond)
		check(20)
		time.Sleep(30 * time.Second)
		check(0xFFFF)
		if _, ok := c.RTT(); ok {
			t.Error("expired RTT still current")
		}
		c.ReportRTT(false)
		check(-1)
		c.rtt.note(0)
		c.ReportRTT(true)
		check(0)
	})
}

func TestRTTTrackerKeepsTheSmallestOfTheLastEight(t *testing.T) {
	var r rttTracker
	if _, ok := r.report(); ok {
		t.Fatal("a sample before any call")
	}
	r.note(40 * time.Millisecond)
	r.note(15 * time.Millisecond)
	r.note(90 * time.Millisecond)
	if ms, ok := r.report(); !ok || ms != 15 {
		t.Fatalf("min = %d %v, want 15", ms, ok)
	}
	// Too large and negative values are not samples.
	r.note(maxRTT + time.Millisecond)
	r.note(-time.Millisecond)
	if ms, _ := r.report(); ms != 15 {
		t.Fatalf("a rejected sample changed the minimum: %d", ms)
	}
	// The 15 ms sample leaves the window after eight newer ones.
	for i := 0; i < rttSamples; i++ {
		r.note(70 * time.Millisecond)
	}
	if ms, _ := r.report(); ms != 70 {
		t.Fatalf("old sample still counted: %d", ms)
	}
	r.note(maxRTT)
	if ms, _ := r.report(); ms != 70 {
		t.Fatalf("min = %d", ms)
	}
}

// statsRTT returns the rtt_ms list of the one room in the server's /api/stats.
func statsRTT(t *testing.T, httpAddr string) []*int {
	t.Helper()
	resp, err := http.Get("http://" + httpAddr + "/api/stats")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	var st struct {
		Rooms []struct {
			Members []string `json:"members"`
			RTT     []*int   `json:"rtt_ms"`
		} `json:"rooms"`
	}
	if err := json.Unmarshal(b, &st); err != nil || len(st.Rooms) != 1 {
		t.Fatalf("stats: %v\n%s", err, b)
	}
	return st.Rooms[0].RTT
}

// A connection that opted in reports its round trip in HEARTBEAT; one that did not sends an empty HEARTBEAT, as
// before. Both against the real server, whose status page shows what it was told.
func TestConformanceHeartbeatReportsRTT(t *testing.T) {
	var httpAddr string
	addr := startServerFlags(t, func() []string { httpAddr = freePort(t); return []string{"-http", httpAddr} })
	ctx := testCtx(t)

	alice, _ := hello(t, addr, "alice", 3658)
	bob, _ := hello(t, addr, "bob", 3659)
	room, err := alice.CreateRoom(ctx, CreateRoom{Max: 4})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bob.JoinRoom(ctx, room.ID, nil); err != nil {
		t.Fatal(err)
	}
	if _, ok := alice.RTT(); !ok {
		t.Fatal("no round trip timed after HELLO and CreateRoom")
	}

	alice.ReportRTT(true) // bob leaves the default
	for _, c := range []*Conn{alice, bob} {
		if err := c.Heartbeat(ctx); err != nil {
			t.Fatal(err)
		}
	}
	// A request after the heartbeats: the server has handled them by the time it answers.
	for _, c := range []*Conn{alice, bob} {
		if _, err := c.SearchRooms(ctx, 0, 10); err != nil {
			t.Fatal(err)
		}
	}
	got := statsRTT(t, httpAddr)
	if len(got) != 2 || got[0] == nil || *got[0] < 0 || *got[0] > 5000 || got[1] != nil {
		t.Fatalf("reports = %v, want a small number for alice and none for bob", got)
	}
}
