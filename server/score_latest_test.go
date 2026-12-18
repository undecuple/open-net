package main

import (
	"fmt"
	"testing"
)

// RECORD_SCORE order 2 and 3 (GET_CAPS capScoreLatest): the player's latest score stands, not their best.

func recordOrder(t *testing.T, c *tc, board uint32, order byte, score int64) (rank uint32, rt byte) {
	t.Helper()
	w := &writer{}
	w.u32(board)
	w.u8(order)
	w.u64(uint64(score))
	w.blob([]byte("gg"))
	rt, r := c.call(msgRecordScore, w.b)
	if rt == msgScoreRecorded {
		rank = r.u32()
	}
	return rank, rt
}

func TestScoreLatestMode(t *testing.T) {
	addr := start(t)
	a := dial(t, addr, "NPWR00002_00", "alice", 0)
	b := dial(t, addr, "NPWR00002_00", "bob", 0)

	// order 2: higher is better, the latest stands (FFA's board 0 rating)
	for i, s := range []struct {
		c      *tc
		score  int64
		want   uint32
		ranked string
	}{
		{a, 1500, 1, "alice=1500"},
		{b, 1400, 2, "alice=1500 bob=1400"},
		{a, 1300, 2, "bob=1400 alice=1300"}, // a worse latest score replaces the better one
		{a, 1450, 1, "alice=1450 bob=1400"},
	} {
		rank, rt := recordOrder(t, s.c, 0, 2, s.score)
		if rt != msgScoreRecorded || rank != s.want {
			t.Fatalf("step %d: type 0x%02X rank %d, want %d", i, rt, rank, s.want)
		}
		if got := fmt.Sprint(rankingOver(t, a, 0)); got != fmt.Sprint(split(s.ranked)) {
			t.Fatalf("step %d: ranking %s, want %s", i, got, s.ranked)
		}
	}

	// order 0 on another board still keeps the best, as before
	recordOver(t, a, 1, 100)
	if rank := recordOver(t, a, 1, 50); rank != 1 {
		t.Fatalf("best mode, a worse score: rank %d", rank)
	}
	if got := rankingOver(t, a, 1); fmt.Sprint(got) != "[alice=100]" {
		t.Fatalf("best mode ranking %v", got)
	}

	// order 3: lower is better, the latest stands (a lap time that may get slower)
	recordOrder(t, a, 2, 3, 60000)
	recordOrder(t, b, 2, 3, 61000)
	if _, rt := recordOrder(t, a, 2, 3, 65000); rt != msgScoreRecorded {
		t.Fatal("order 3 refused")
	}
	if got := rankingOver(t, a, 2); fmt.Sprint(got) != "[bob=61000 alice=65000]" {
		t.Fatalf("order 3 ranking %v", got)
	}

	// order 1 and the old "any other value" rule are unchanged: 1 is lower-better and keeps the best, 4 and 255 act as 0
	recordOrder(t, a, 3, 1, 70)
	recordOrder(t, a, 3, 1, 90) // worse: the 70 stays
	if got := rankingOver(t, a, 3); fmt.Sprint(got) != "[alice=70]" {
		t.Fatalf("order 1 ranking %v", got)
	}
	for i, o := range []byte{4, 7, 255} {
		board := uint32(10 + i)
		recordOrder(t, a, board, o, 10)
		recordOrder(t, a, board, o, 5) // lower, so under "higher is better" the 10 stays
		if got := rankingOver(t, a, board); fmt.Sprint(got) != "[alice=10]" {
			t.Fatalf("order %d ranking %v, want the best (10) kept", o, got)
		}
	}
}

func split(s string) []string {
	var out []string
	cur := ""
	for _, r := range s {
		if r == ' ' {
			out = append(out, cur)
			cur = ""
		} else {
			cur += string(r)
		}
	}
	return append(out, cur)
}
