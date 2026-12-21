package client

import "testing"

// A complete reply with fewer than four payload bytes has no request id: it is dropped, as the Python and C clients
// do, and the connection goes on to the next frame.
func TestDropReplyWithoutID(t *testing.T) {
	ch := make(chan frame, 1)
	c := &Conn{waiting: map[uint32]chan frame{0: ch}}
	for n := 3; n >= 0; n-- {
		if err := c.dispatch(typeError, make([]byte, n)); err != nil {
			t.Fatalf("%d-byte reply ended connection: %v", n, err)
		}
	}
	if err := c.dispatch(typeOK, make([]byte, 4)); err != nil || len(ch) != 1 || (<-ch).t != typeOK {
		t.Fatalf("lost the following reply: %v", err)
	}
}
