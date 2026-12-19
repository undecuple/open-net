// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"bytes"
	"context"
	"io"
	"net"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestCClientAdmission scripts TCP replies around the real UDP probe. The C process keeps its
// failed host alive while it retries. We must see EOF from that host before answering the retry.
func TestCClientAdmission(t *testing.T) {
	cc := nativeCC(t, "client/test_admission.c")
	exe := filepath.Join(t.TempDir(), "test_admission")
	args := []string{"-std=gnu11", "-Wall", "-Wextra", "-Werror", "../client/psnr.c", "../client/psnr_peer.c",
		"../client/psnr_pair.c", "../client/psnr_room.c", "../client/test_admission.c", "-o", exe}
	if out, err := exec.Command(cc, args...).CombinedOutput(); err != nil {
		t.Fatalf("build admission client: %v\n%s", err, out)
	}
	for _, kit := range []string{"pair", "room"} {
		for _, mode := range []string{"legacy", "no-codes", "bad-caps", "occupied", "denied", "wrong-mode", "bad-code", "member", "drop", "silent", "lost", "public", "digits-only", "digits-stale", "digits-mixed", "digits-full", "digits-admitted"} {
			t.Run(kit+"/"+mode, func(t *testing.T) {
				ln, pc, err := listenTestTCPUDP(randomTestPort, 100)
				if err != nil {
					t.Fatal(err)
				}
				defer ln.Close()
				defer pc.Close()
				s := NewServer(1, false)
				host := &client{id: 1, token: 1, ip: [4]byte{127, 0, 0, 1}, commID: "ADMISSION", onlineID: "host"}
				s.clients[host.id] = host
				go s.ServeUDP(pc)
				_, port, _ := net.SplitHostPort(ln.Addr().String())
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				cmd := exec.CommandContext(ctx, exe, port, kit, mode)
				var out bytes.Buffer
				cmd.Stderr = &out
				if err := cmd.Start(); err != nil {
					t.Fatal(err)
				}
				defer func() {
					if t.Failed() {
						cancel()
					}
					if err := cmd.Wait(); err != nil {
						t.Errorf("admission client: %v\n%s", err, &out)
					}
				}()
				ln.(*net.TCPListener).SetDeadline(time.Now().Add(5 * time.Second))
				serveHost(t, ln, s, host, mode)
				if mode != "public" && !strings.HasPrefix(mode, "digits-") {
					serveHost(t, ln, s, host, "invite")
				}
			})
		}
	}
}

func serveHost(t *testing.T, ln net.Listener, s *Server, host *client, mode string) {
	t.Helper()
	c, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(3 * time.Second))
	read := func(want byte) *reader {
		t.Helper()
		typ, p, err := readPacket(c)
		if err != nil || typ != want || len(p) < 4 {
			t.Fatalf("%s: want request %#x, got %#x (%d bytes), %v", mode, want, typ, len(p), err)
		}
		return &reader{b: p}
	}
	send := func(typ byte, p []byte) {
		t.Helper()
		if err := writePacket(c, typ, p); err != nil {
			t.Fatal(err)
		}
	}
	disconnected := func() {
		t.Helper()
		if typ, _, err := readPacket(c); err != io.EOF {
			t.Fatalf("%s: want client disconnect, got request %#x, %v", mode, typ, err)
		}
	}

	_, ack := s.helloAck(host, read(msgHello).u32(), host.commID, host.token, 0)
	if mode == "legacy" || mode == "public" {
		ack = ack[:16] // Older server without the optional HELLO_ACK flags.
	}
	send(msgHelloAck, ack)
	if strings.HasPrefix(mode, "digits-") {
		code := read(msgJoinByCode)
		req := code.u32()
		if string(code.take(8)) != "12345678" || code.u16() != 0 || code.err != nil || len(code.b) != 0 {
			t.Fatal("expected eight invite digits and empty member data")
		}
		if mode == "digits-full" {
			send(msgError, errReply(req, errRoomFull))
		} else {
			send(msgError, errReply(req, errNotFound))
		}
		if mode == "digits-mixed" || mode == "digits-admitted" {
			join := read(msgJoinRoom)
			id := join.u32()
			if join.u64() != 12345678 || join.u16() != 0 || join.err != nil || len(join.b) != 0 {
				t.Fatal("expected matching numeric ID and empty member data")
			}
			if mode == "digits-admitted" {
				owner := &member{id: 2, c: &client{id: 2, onlineID: "owner", ip: [4]byte{127, 0, 0, 1}}}
				guest := &member{id: 1, c: host}
				r := &room{id: 12345678, owner: owner.id, members: []*member{owner, guest}, max: 2, srv: s}
				s.mu.Lock()
				joined := r.joinedReply(id, guest)
				s.mu.Unlock()
				send(msgRoomJoined, joined)
				leave := read(msgLeaveRoom)
				leave.u32()
				if leave.u64() != r.id || leave.err != nil || len(leave.b) != 0 {
					t.Fatal("expected leave for the admitted numeric room")
				}
			} else {
				send(msgError, errReply(id, errRoomFull))
			}
		}
		disconnected()
		return
	}
	if mode != "public" {
		req := read(msgGetCaps).u32()
		if mode == "legacy" {
			send(msgError, errReply(req, errBadRequest))
			disconnected()
			return
		}
		s.mu.Lock()
		_, caps := s.getCaps(host, req, &reader{})
		s.mu.Unlock()
		switch mode {
		case "no-codes":
			caps[7] &^= capRoomCodes // Even if HELLO_ACK advertised codes, GET_CAPS must confirm.
		case "bad-caps":
			caps = caps[:8] // The bit is present but the version blob is missing.
		}
		send(msgCaps, caps)
		if mode == "no-codes" || mode == "bad-caps" {
			disconnected()
			return
		}
	}

	me := &member{id: 1, c: host}
	early := &member{id: 2, c: &client{id: 2, onlineID: "early"}}
	r := &room{id: 42, owner: me.id, members: []*member{me}, srv: s}
	if mode == "occupied" {
		r.members = append(r.members, early)
	}
	create := read(msgCreateRoom)
	req := create.u32()
	r.max = create.u8()
	s.mu.Lock()
	joined := r.joinedReply(req, me)
	s.mu.Unlock()
	send(msgRoomJoined, joined)
	if mode == "occupied" {
		disconnected()
		return
	}
	if mode == "public" {
		read(msgLeaveRoom)
		return
	}
	access := read(msgSetRoomAccess)
	req = access.u32()
	if access.u64() != r.id || access.u8() != accessCode {
		t.Fatal("expected invite-only access for the created room")
	}
	switch mode {
	case "denied":
		send(msgError, errReply(req, errBadRequest))
	case "wrong-mode":
		send(msgRoomAccess, accessReply(req, r))
	case "bad-code":
		send(msgRoomAccess, accessReply(req, &room{code: "ABCD234!"}))
	case "member", "lost":
		if mode == "lost" {
			// Confirm admission, publish a member, then close a live session.
			send(msgRoomAccess, accessReply(req, &room{code: "ABCD2345"}))
		}
		w := &writer{}
		w.u64(r.id)
		r.putMember(w, early, host)
		send(msgMemberJoined, w.b)
		if mode == "lost" {
			return
		}
	case "drop":
		return
	case "silent":
		// Leave the request unanswered. The client must end admission on its own deadline.
	case "invite":
		send(msgRoomAccess, accessReply(req, &room{code: "ABCD2345"}))
		read(msgLeaveRoom)
		return
	}
	disconnected()
}
