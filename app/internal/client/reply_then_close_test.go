package client

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"
)

// slowWriteConn pauses after each write, so the reply and the hang-up are both in before the caller waits for them.
type slowWriteConn struct{ net.Conn }

func (c slowWriteConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	time.Sleep(2 * time.Millisecond)
	return n, err
}

// A server that answers and hangs up straight away (an ERROR, then close, as when it refuses a connection) must be
// heard every time: the reply is already queued when the connection ends (found by FuzzConnReplies).
func TestReplyBeforeHangUpIsNotLost(t *testing.T) {
	caps := (&wbuf{}).u32(0).u32(0x7F1F).blob("0.18.0").b
	refusal := (&wbuf{}).u32(0).u32(uint32(ErrRoomFull)).b
	for i := 0; i < 100; i++ {
		nc, peer := net.Pipe()
		c := newConn(slowWriteConn{nc})
		go func() {
			typ, p, err := readFrame(peer)
			if err != nil {
				return
			}
			body, rt := caps, byte(typeCaps)
			if typ == typeLeaveRoom {
				body, rt = refusal, typeError
			}
			out := append([]byte(nil), body...)
			copy(out, p[:4])
			writeFrame(peer, rt, out)
			peer.Close()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		if i%2 == 0 {
			got, err := c.Caps(ctx, 0)
			if err != nil || got.Bits != 0x7F1F || got.Version != "0.18.0" {
				t.Fatalf("round %d: caps %+v, %v", i, got, err)
			}
		} else {
			var se *ServerError
			if err := c.LeaveRoom(ctx, 1); !errors.As(err, &se) || se.Code != ErrRoomFull {
				t.Fatalf("round %d: leave room answered %v, want the server's error", i, err)
			}
		}
		cancel()
		c.Close()
	}
}
