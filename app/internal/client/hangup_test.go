package client

import (
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

// checkEnded fails unless err reports an ended connection the way ErrClosed's comment promises, while still naming
// why it ended.
func checkEnded(t *testing.T, what string, err error, cause error, causeText string) {
	t.Helper()
	if !errors.Is(err, ErrClosed) {
		t.Errorf("%s: %v, want an error that is ErrClosed", what, err)
	}
	if cause != nil && !errors.Is(err, cause) {
		t.Errorf("%s: %v, want the cause %v kept", what, err, cause)
	}
	if err != nil && !strings.Contains(err.Error(), causeText) {
		t.Errorf("%s: %q does not name the cause %q", what, err.Error(), causeText)
	}
}

// A server that hangs up ends the connection just as Close does: waiting requests, later requests and KeepAlive all
// return an error that is ErrClosed, and its text still says why.
func TestServerHangUpIsErrClosed(t *testing.T) {
	nc, peer := net.Pipe()
	c := newConn(nc)
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	go func() {
		readFrame(peer) // take the request, then hang up without answering
		peer.Close()
	}()
	_, err := c.SearchRooms(ctx, 0, 1)
	checkEnded(t, "request waiting at the hang-up", err, io.EOF, "EOF")

	select {
	case <-c.done:
	case <-ctx.Done():
		t.Fatal("connection did not end after the hang-up")
	}
	_, err = c.SearchRooms(ctx, 0, 1)
	checkEnded(t, "request after the hang-up", err, io.EOF, "EOF")
	checkEnded(t, "KeepAlive after the hang-up", c.KeepAlive(ctx, time.Hour), io.EOF, "EOF")
}

// A connection the client closes still reports plain ErrClosed.
func TestCloseIsErrClosed(t *testing.T) {
	nc, peer := net.Pipe()
	defer peer.Close()
	c := newConn(nc)
	c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, err := c.SearchRooms(ctx, 0, 1)
	checkEnded(t, "request after Close", err, nil, "connection closed")
	checkEnded(t, "KeepAlive after Close", c.KeepAlive(ctx, time.Hour), nil, "connection closed")
}
