package main

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// cc is a C compiler on PATH, or "" when there is none.
func cc() string {
	for _, name := range []string{"cc", "gcc", "clang"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	return ""
}

// TestCClientDecoders builds client/test_decoders.c and runs its golden-byte tests: every typed decoder for a reply or push
// that is not a list, each also cut at every length, given a byte too many and given every other message type.
func TestCClientDecoders(t *testing.T) {
	compiler := cc()
	if compiler == "" {
		t.Skip("no C compiler on PATH; client/test_decoders.c not run")
	}
	exe := filepath.Join(t.TempDir(), "test_decoders")
	args := []string{"-std=gnu11", "-Wall", "-Wextra", "-Werror", "-I../client", "../client/psnr.c", "../client/test_decoders.c", "-o", exe}
	if runtime.GOOS == "windows" {
		args = append(args, "-lws2_32")
	}
	if out, err := exec.Command(compiler, args...).CombinedOutput(); err != nil {
		t.Fatalf("build test_decoders: %v\n%s", err, out)
	}
	out, err := exec.Command(exe).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "test_decoders: passed") {
		t.Fatalf("test_decoders: %v\n%s", err, out)
	}
}

// liveFrame is a reply or push as the C client's psnr_poll hands it over: the type, and the payload after the request id
// for a reply.
type liveFrame struct {
	typ     byte
	payload []byte
}

// describe is what the C test prints for a frame, worked out here with the server's own reader.
func describe(f liveFrame) string {
	r := &reader{b: f.payload}
	var s string
	switch f.typ {
	case msgRoomAccess:
		mode := r.u8()
		code := r.take(8)
		s = fmt.Sprintf("ROOM_ACCESS mode=%d code=%s", mode, strings.TrimRight(string(code), "\x00"))
	case msgScoreRecorded:
		s = fmt.Sprintf("SCORE_RECORDED rank=%d", r.u32())
	case msgStreamReady:
		s = "STREAM_READY"
	case msgMemberJoined:
		room, id, user := r.u64(), r.u16(), r.u32()
		name := r.str(16)
		r.take(4)
		port, owner := r.u16(), r.u8()
		s = fmt.Sprintf("MEMBER_JOINED room=%d member=%d user=%d name=%s owner=%d port=%d data=%s", room, id, user, name, owner, port, r.blob())
	case msgMemberLeft:
		s = fmt.Sprintf("MEMBER_LEFT room=%d member=%d owner=%d", r.u64(), r.u16(), r.u16())
	case msgRoomData:
		room, which := r.u64(), r.u8()
		data := r.blob()
		if which == 2 {
			s = fmt.Sprintf("ROOM_DATA room=%d which=%d data=%d", room, which, (&reader{b: data}).u32())
		} else {
			s = fmt.Sprintf("ROOM_DATA room=%d which=%d data=%s", room, which, data)
		}
	case msgRoomMsg:
		s = fmt.Sprintf("ROOM_MSG room=%d from=%d to=%d data=%s", r.u64(), r.u16(), r.u16(), r.blob())
	case msgKicked:
		s = fmt.Sprintf("KICKED room=%d", r.u64())
	case msgRoute:
		s = fmt.Sprintf("ROUTE room=%d user=%d flags=%d", r.u64(), r.u32(), r.u8())
	case msgPeerKey:
		s = fmt.Sprintf("PEER_KEY room=%d user=%d key=%s", r.u64(), r.u32(), hex.EncodeToString(r.take(16)))
	case msgStreamOffer:
		s = fmt.Sprintf("STREAM_OFFER stream=%d from=%d vport=%d", r.u32(), r.u32(), r.u16())
	default:
		return fmt.Sprintf("0x%02X UNKNOWN", f.typ)
	}
	if r.err != nil || len(r.b) != 0 {
		return fmt.Sprintf("model could not read 0x%02X exactly: %v, %d bytes left", f.typ, r.err, len(r.b))
	}
	return s
}

// TestCClientDecodesLiveFrames records every reply and push in the list below from a running server (relay on) and has
// the C decoders read them. Their output must equal what the server's own reader makes of the same bytes.
func TestCClientDecodesLiveFrames(t *testing.T) {
	compiler := cc()
	if compiler == "" {
		t.Skip("no C compiler on PATH; client/test_decoders.c not run")
	}
	exe := filepath.Join(t.TempDir(), "test_decoders")
	args := []string{"-std=gnu11", "-Wall", "-Wextra", "-Werror", "-I../client", "../client/psnr.c", "../client/test_decoders.c", "-o", exe}
	if runtime.GOOS == "windows" {
		args = append(args, "-lws2_32")
	}
	if out, err := exec.Command(compiler, args...).CombinedOutput(); err != nil {
		t.Fatalf("build test_decoders: %v\n%s", err, out)
	}

	_, addr := startRelay(t, true)
	var frames []liveFrame
	reply := func(rt byte, r *reader) { frames = append(frames, liveFrame{rt, append([]byte(nil), r.b...)}) }
	pushes := func(c *tc) {
		for _, p := range collect(c) {
			frames = append(frames, liveFrame{p.t, append([]byte(nil), p.p...)})
		}
	}

	a, b := join(t, addr, "alice"), join(t, addr, "bob")
	ca, cb := a.c, b.c
	for _, c := range []*tc{ca, cb} {
		if rt, _ := c.call(msgPeerAuth, nil); rt != msgOK {
			t.Fatalf("PEER_AUTH: 0x%02X", rt)
		}
	}
	cw := &writer{}
	cw.u8(4)
	cw.u32(0xA5)
	cw.blob([]byte("ext"))
	cw.blob([]byte("int"))
	cw.blob([]byte("md-a"))
	rt, r := ca.call(msgCreateRoom, cw.b)
	if rt != msgRoomJoined {
		t.Fatalf("CREATE_ROOM: 0x%02X", rt)
	}
	room := r.u64()

	jw := &writer{}
	jw.u64(room)
	jw.blob([]byte("md-b"))
	rt, r = cb.call(msgJoinRoom, jw.b)
	if rt != msgRoomJoined {
		t.Fatalf("JOIN_ROOM: 0x%02X", rt)
	}
	r.u64()
	bobMember := r.u16()
	pushes(ca) // MEMBER_JOINED, ROUTE, PEER_KEY
	pushes(cb) // ROUTE, PEER_KEY

	// the relay: STREAM_OFFER to bob, STREAM_READY on both legs
	w := &writer{}
	w.u32(a.id)
	w.u32(a.token)
	w.u32(b.id)
	w.u16(3658)
	legA := streamFirst(t, addr, msgStreamConnect, w.b)
	var offer []byte
	for {
		rt, body := cb.read()
		if rt == msgStreamOffer {
			offer = body
			break
		}
	}
	frames = append(frames, liveFrame{msgStreamOffer, offer})
	acw := &writer{}
	acw.u32(b.id)
	acw.u32(b.token)
	acw.u32((&reader{b: offer}).u32())
	legB := streamFirst(t, addr, msgStreamAccept, acw.b)
	for _, leg := range []*tc{legA, legB} {
		leg.conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		rt, body, err := readPacket(leg.conn)
		if err != nil || rt != msgStreamReady || len(body) < 4 {
			t.Fatalf("stream leg: 0x%02X %v", rt, err)
		}
		frames = append(frames, liveFrame{rt, body[4:]})
	}

	// ROOM_ACCESS public, invite-only, public again
	aw := &writer{}
	aw.u64(room)
	rt, r = ca.call(msgGetRoomAccess, aw.b)
	reply(rt, r)
	aw.u8(1)
	rt, r = ca.call(msgSetRoomAccess, aw.b)
	reply(rt, r)
	aw.b = aw.b[:8]
	aw.u8(0)
	rt, r = ca.call(msgSetRoomAccess, aw.b)
	reply(rt, r)

	// ROOM_DATA for each `which`, and ROOM_MSG to everyone and to bob alone
	for _, d := range []struct {
		which byte
		data  []byte
	}{{0, []byte("E2")}, {1, []byte("I3")}, {2, []byte{0, 0, 0, 0x2A}}} {
		dw := &writer{}
		dw.u64(room)
		dw.u8(d.which)
		dw.blob(d.data)
		if rt, _ := ca.call(msgSetRoomData, dw.b); rt != msgOK {
			t.Fatalf("SET_ROOM_DATA %d: 0x%02X", d.which, rt)
		}
	}
	for _, to := range []uint16{0, bobMember} {
		mw := &writer{}
		mw.u64(room)
		mw.u16(to)
		mw.blob([]byte("hi"))
		if rt, _ := ca.call(msgRoomMessage, mw.b); rt != msgOK {
			t.Fatalf("ROOM_MESSAGE: 0x%02X", rt)
		}
	}
	pushes(cb)

	// SCORE_RECORDED
	rw := &writer{}
	rw.u32(7)
	rw.u8(0)
	rw.u64(500)
	rw.blob([]byte("c"))
	rt, r = ca.call(msgRecordScore, rw.b)
	reply(rt, r)

	// KICKED to bob, MEMBER_LEFT to alice
	kw := &writer{}
	kw.u64(room)
	kw.u16(bobMember)
	if rt, _ := ca.call(msgKickMember, kw.b); rt != msgOK {
		t.Fatalf("KICK_MEMBER: 0x%02X", rt)
	}
	pushes(cb)
	pushes(ca)

	seen := map[byte]bool{}
	var in bytes.Buffer
	var want []string
	for _, f := range frames {
		seen[f.typ] = true
		fmt.Fprintf(&in, "%02x %s\n", f.typ, hex.EncodeToString(f.payload))
		want = append(want, describe(f))
	}
	for _, typ := range []byte{msgRoomAccess, msgScoreRecorded, msgStreamReady, msgMemberJoined, msgMemberLeft, msgRoomData, msgRoomMsg, msgKicked, msgRoute, msgPeerKey, msgStreamOffer} {
		if !seen[typ] {
			t.Errorf("the scenario never produced message 0x%02X", typ)
		}
	}
	file := filepath.Join(t.TempDir(), "frames.txt")
	if err := os.WriteFile(file, in.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(exe, "live", file).CombinedOutput()
	if err != nil {
		t.Fatalf("test_decoders live: %v\n%s", err, out)
	}
	// Windows C stdio writes CRLF. Keep every character of each decoded frame.
	lines := strings.ReplaceAll(string(out), "\r\n", "\n")
	got := strings.Split(strings.TrimSuffix(lines, "\n"), "\n")
	if len(got) != len(want) {
		t.Fatalf("the C decoders printed %d lines for %d frames:\n%s", len(got), len(want), out)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("frame %d (0x%02X):\n  C decoder: %s\n  server's reader: %s", i, frames[i].typ, got[i], want[i])
		}
	}
	t.Logf("%d live frames decoded:\n%s", len(frames), strings.Join(got, "\n"))
}
