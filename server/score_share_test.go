package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"regexp"
	"strings"
	"testing"

	"github.com/sp00nznet/psnr/server/store"
)

// dialFrom is dial from the loopback address src (127.0.0.x), so a test can play several remote addresses. It skips
// the test where the system has only 127.0.0.1.
func dialFrom(t *testing.T, addr, src, commID, onlineID string) *tc {
	t.Helper()
	d := net.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP(src)}}
	conn, err := d.Dial("tcp", addr)
	if err != nil {
		t.Skipf("cannot connect from %s: %v", src, err)
	}
	return helloConn(t, conn, commID, onlineID, 0)
}

func recordBody(board uint32, score int64) []byte {
	w := &writer{}
	w.u32(board)
	w.u8(0)
	w.u64(uint64(score))
	w.blob(nil)
	return w.b
}

// scoreShareLimits is a store of 300 entries and 40 titles, small enough to fill in a test, with the share limits in
// the same proportion as the defaults.
func scoreShareLimits(perAddr bool) store.Limits {
	l := store.Limits{Titles: 40, BoardsPerTitle: 1000, EntriesPerBoard: 1000, Entries: 300,
		EntriesPerTitle: 150, EntriesPerName: 50, NewPerSource: 100, TitlesPerSource: 4}
	if !perAddr {
		l.NewPerSource, l.TitlesPerSource = 0, 0
	}
	return l
}

// fillScores plays one address that records scores under many names and titles until the store refuses it, then a
// player from another address records the first score of a title nobody has used. It returns the entries the first
// address got in and the type of the second player's answer.
func fillScores(t *testing.T, l store.Limits, titles, names, boards int) (accepted int, other byte) {
	// Configure the server before it serves: a field written after Serve has started races with the accept loop.
	s := NewServer(10, false)
	s.scores = store.NewMemoryWith(l)
	s.maxPerAddr = 0 // the test closes each connection, but the server may count it a moment longer
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go s.Serve(ln)
	addr := ln.Addr().String()
	for ti := 0; ti < titles; ti++ {
		for ni := 0; ni < names; ni++ {
			c := dialFrom(t, addr, "127.0.0.2", fmt.Sprintf("NPWR9%04d_00", ti), fmt.Sprintf("f%02d%02d", ti, ni))
			for b := 0; b < boards; b++ {
				rt, _ := c.call(msgRecordScore, recordBody(uint32(b), 1))
				if rt != msgScoreRecorded {
					break
				}
				accepted++
			}
			c.conn.Close()
		}
	}
	v := dialFrom(t, addr, "127.0.0.9", "NPWR00001_00", "realplayer")
	rt, _ := v.call(msgRecordScore, recordBody(1, 42))
	return accepted, rt
}

// One address cannot fill the score store so that another title's first score is refused: its new entries stop at
// the per-address limit. The control turns the per-address limits off and shows the same address then fills it.
func TestScoreStoreOneAddressCannotFill(t *testing.T) {
	accepted, other := fillScores(t, scoreShareLimits(true), 6, 3, 50)
	if accepted != 100 || other != msgScoreRecorded {
		t.Fatalf("one address got %d entries in (want the limit, 100); another title's first score: 0x%02X, want SCORE_RECORDED", accepted, other)
	}
	t.Run("control without the per-address limit", func(t *testing.T) {
		accepted, other := fillScores(t, scoreShareLimits(false), 6, 3, 50)
		if accepted != 300 || other != msgError {
			t.Fatalf("without the limit one address got %d entries in and the other got 0x%02X; want 300 and ERROR: the scenario no longer fills the store", accepted, other)
		}
	})
}

// One address cannot use up the titles either: it may start the boards of at most TitlesPerSource titles.
func TestScoreStoreOneAddressCannotUseUpTitles(t *testing.T) {
	accepted, other := fillScores(t, scoreShareLimits(true), 45, 1, 1)
	if accepted != 4 || other != msgScoreRecorded {
		t.Fatalf("one address started %d titles (want the limit, 4); another title's first score: 0x%02X, want SCORE_RECORDED", accepted, other)
	}
	t.Run("control without the per-address limit", func(t *testing.T) {
		accepted, other := fillScores(t, scoreShareLimits(false), 45, 1, 1)
		if accepted != 40 || other != msgError {
			t.Fatalf("without the limit one address started %d titles and the other got 0x%02X; want 40 and ERROR", accepted, other)
		}
	})
}

// The settings reach the store: -max-scores-per-addr sets the per-address entry limit (0 also turns off the
// per-address title limit) and -max-scores-per-name the per-name one.
func TestScoreLimitsFromSettings(t *testing.T) {
	if l := scoreLimits(defaultScoresPerAddr, defaultScoresPerName); l.NewPerSource != 5000 || l.EntriesPerName != 2000 || l.TitlesPerSource != 64 || l.Entries != 100000 {
		t.Fatalf("defaults: %+v", l)
	}
	if l := scoreLimits(0, 0); l.NewPerSource != 0 || l.TitlesPerSource != 0 || l.EntriesPerName != 0 || l.EntriesPerTitle == 0 {
		t.Fatalf("0 and 0: %+v", l)
	}
}

// The admin API clears a title, a name, or a name in a title; the write token only.
func TestAdminScoresClear(t *testing.T) {
	a, token := startModeration(t, moderationFile(t, ""))
	addr := startModeratedGame(t, a)
	for i, who := range []struct{ title, name string }{{"NPWR00001_00", "alice"}, {"NPWR00001_00", "bob"}, {"NPWR00002_00", "carol"}} {
		c := dial(t, addr, who.title, who.name, 0)
		for b := uint32(1); b <= 3; b++ {
			if rt, _ := c.call(msgRecordScore, recordBody(b, int64(i))); rt != msgScoreRecorded {
				t.Fatalf("%s board %d: 0x%02X", who.name, b, rt)
			}
		}
	}
	const path = "/admin/v1/scores/clear"
	moderationRequest(t, a, http.MethodPost, path, testAdminToken, `{"title":"NPWR00001_00"}`, http.StatusForbidden)
	moderationRequest(t, a, http.MethodPost, path, "", `{"title":"NPWR00001_00"}`, http.StatusUnauthorized)
	moderationRequest(t, a, http.MethodGet, path, token, "", http.StatusMethodNotAllowed)
	for _, bad := range []string{`{}`, `{"title":""}`, `{"title":"` + strings.Repeat("x", 13) + `"}`,
		`{"online_id":"` + strings.Repeat("x", 17) + `"}`, `{"title":"x","extra":1}`, `not json`} {
		moderationRequest(t, a, http.MethodPost, path, token, bad, http.StatusBadRequest)
	}
	// A token that was rotated out while the body was read clears nothing.
	stale := sha256.Sum256([]byte("a write token that was rotated out"))
	w := httptest.NewRecorder()
	a.clearScores(w, httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"title":"NPWR00001_00"}`)), &stale)
	if boards, _ := a.s.scores.Boards(context.Background()); w.Code != http.StatusUnauthorized || len(boards) != 6 {
		t.Fatalf("stale token: status %d, %d boards left, want 401 and 6", w.Code, len(boards))
	}
	clear := func(body, want string) {
		t.Helper()
		if got := strings.TrimSpace(moderationRequest(t, a, http.MethodPost, path, token, body, http.StatusOK)); got != want {
			t.Fatalf("%s: answer %s, want %s", body, got, want)
		}
	}
	clear(`{"title":"NPWR00001_00","online_id":"bob"}`, `{"schema":1,"removed":3}`)
	clear(`{"online_id":"carol"}`, `{"schema":1,"removed":3}`)
	clear(`{"title":"NPWR00001_00"}`, `{"schema":1,"removed":3}`)
	clear(`{"title":"NPWR00001_00"}`, `{"schema":1,"removed":0}`)
	if boards, _ := a.s.scores.Boards(context.Background()); len(boards) != 0 {
		t.Fatalf("boards left: %+v", boards)
	}
}

// A player's score source is the same key as the connection limit's: an IPv6 address counts as its /64, so the
// addresses of one /64 share the per-address score limits and another /64 does not.
func TestScoreSourceIsTheAddressKey(t *testing.T) {
	s := NewServer(10, false)
	source := func(a string) string {
		c := &client{commID: "NPWR00001_00", onlineID: "alice", addr: netip.MustParseAddr(a)}
		who, ok := s.scoreIdentity(c)
		if !ok {
			t.Fatalf("%s: no identity", a)
		}
		return who.source
	}
	if a, b := source("2001:db8:1:2::1"), source("2001:db8:1:2:ffff::9"); a != b {
		t.Fatalf("one /64 gave two sources: %q and %q", a, b)
	}
	if a, b := source("2001:db8:1:2::1"), source("2001:db8:1:3::1"); a == b {
		t.Fatalf("two /64s gave one source %q", a)
	}
	if a, b := source("192.0.2.7"), source("192.0.2.8"); a == b {
		t.Fatalf("two IPv4 addresses gave one source %q", a)
	}
}

// The two settings reach the store each as itself, through the real start-up: with -max-scores-per-name 1 a name gets
// one entry and a second name from the same address still gets its own, which -max-scores-per-addr 1 would refuse.
func TestScoreLimitFlagsReachTheStore(t *testing.T) {
	_, log := startMain(t, nil, "-db", "memory", "-max-scores-per-name", "1", "-max-scores-per-addr", "1000")
	m := regexp.MustCompile(`clients=(\S+)`).FindStringSubmatch(log)
	if m == nil {
		t.Fatalf("no address in the start-up log:\n%s", log)
	}
	a := dial(t, m[1], "NPWR00001_00", "alice", 0)
	if rt, _ := a.call(msgRecordScore, recordBody(1, 1)); rt != msgScoreRecorded {
		t.Fatalf("alice's first entry: 0x%02X", rt)
	}
	if rt, _ := a.call(msgRecordScore, recordBody(2, 1)); rt != msgError {
		t.Fatalf("alice's second entry with -max-scores-per-name 1: 0x%02X, want ERROR", rt)
	}
	b := dial(t, m[1], "NPWR00001_00", "bob", 0)
	if rt, _ := b.call(msgRecordScore, recordBody(1, 1)); rt != msgScoreRecorded {
		t.Fatalf("bob's first entry from the same address: 0x%02X, want SCORE_RECORDED (the per-address limit is 1000)", rt)
	}
}
