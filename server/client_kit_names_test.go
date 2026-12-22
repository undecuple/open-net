package main

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// kitNameTaken runs client/test_kit_names.c (a subtest of TestCClientPairCore, so CI's list of required C tests stays as
// it is): a pair and a room kit started against a stand-in server that answers every HELLO with ERROR name taken end with
// their own name-taken error (E_NAME_TAKEN), not "refused" or "unreachable". The real server refuses a name only while
// another address holds it, which one loopback process cannot set up.
func kitNameTaken(t *testing.T) {
	cc := nativeCC(t, "client/test_kit_names.c")
	exe := filepath.Join(t.TempDir(), "test_kit_names")
	args := []string{"-std=gnu11", "-Wall", "-Wextra", "../client/psnr.c", "../client/psnr_peer.c", "../client/psnr_pair.c",
		"../client/psnr_room.c", "../client/test_kit_names.c", "-o", exe}
	if out, err := exec.Command(cc, args...).CombinedOutput(); err != nil {
		t.Fatalf("build native kit names test: %v\n%s", err, out)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	var hellos atomic.Int32
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go refuseEveryName(c, &hellos)
		}
	}()
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, exe, port).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "native kit names passed") {
		t.Fatalf("native kit names: %v (context %v)\n%s", err, ctx.Err(), out)
	}
	if n := hellos.Load(); n != 2 {
		t.Fatalf("the stand-in got %d HELLOs, want 2 (one per kit, no retry after a taken name)\n%s", n, out)
	}
}

// refuseEveryName answers each HELLO on c with ERROR name taken and closes c on anything else.
func refuseEveryName(c net.Conn, hellos *atomic.Int32) {
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(20 * time.Second))
	h := make([]byte, 3)
	for {
		if _, err := io.ReadFull(c, h); err != nil {
			return
		}
		body := make([]byte, binary.BigEndian.Uint16(h[1:]))
		if _, err := io.ReadFull(c, body); err != nil || len(body) < 4 || h[0] != msgHello {
			return
		}
		hellos.Add(1)
		reply := []byte{msgError, 0, 8, body[0], body[1], body[2], body[3], 0, 0, 0, errNameTaken}
		if _, err := c.Write(reply); err != nil {
			return
		}
	}
}

// kitConnectWait runs client/test_kit_connect_wait.c (a subtest of TestCClientPairCore) against a stand-in server that
// accepts and never answers HELLO. For both kits: a psnr_*_wait that runs out while connecting leaves the kit connecting
// with no error and the next wait connects again; waits that keep running out end at the overall timeout with E_SERVER;
// psnr_*_step ends the connect at connect_ms with E_SERVER.
func kitConnectWait(t *testing.T) {
	cc := nativeCC(t, "client/test_kit_connect_wait.c")
	exe := filepath.Join(t.TempDir(), "test_kit_connect_wait")
	args := []string{"-std=gnu11", "-Wall", "-Wextra", "../client/psnr.c", "../client/psnr_peer.c", "../client/psnr_pair.c",
		"../client/psnr_room.c", "../client/test_kit_connect_wait.c", "-o", exe}
	if out, err := exec.Command(cc, args...).CombinedOutput(); err != nil {
		t.Fatalf("build native kit connect wait test: %v\n%s", err, out)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	var conns atomic.Int32
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			conns.Add(1)
			go func() { // read and never answer, until the kit closes or the test ends
				defer c.Close()
				_ = c.SetDeadline(time.Now().Add(30 * time.Second))
				_, _ = io.Copy(io.Discard, c)
			}()
		}
	}()
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, exe, port).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "native kit connect wait passed") {
		t.Fatalf("native kit connect wait: %v (context %v)\n%s", err, ctx.Err(), out)
	}
	// Per kit: two waits that each connect, at least one before the overall timeout, one step.
	if n := conns.Load(); n < 8 {
		t.Fatalf("the stand-in saw %d connections, want at least 8\n%s", n, out)
	}
}
