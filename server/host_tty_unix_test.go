//go:build unix

package main

import (
	"io"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"
)

// refusingReader fails its first reads with EIO, as a terminal does to a background job once SIGTTIN is ignored, then reads r.
type refusingReader struct {
	refusals int
	r        io.Reader
}

func (f *refusingReader) Read(b []byte) (int, error) {
	if f.refusals > 0 {
		f.refusals--
		return 0, syscall.EIO
	}
	return f.r.Read(b)
}

// TestHostConsoleWaitsOutTerminalRefusals: reads the terminal refuses (a background job) are tried again, so "pass" typed
// after `fg` still works; they do not end the console.
func TestHostConsoleWaitsOutTerminalRefusals(t *testing.T) {
	defer func(d time.Duration) { consoleRetry = d }(consoleRetry)
	consoleRetry = time.Millisecond
	out := &syncBuf{}
	hostConsole(&refusingReader{refusals: 3, r: strings.NewReader("pass\n")}, out, consoleKey(t), dataMemory)
	if s := out.String(); !regexp.MustCompile(`(?m)^v1\.\S+$`).MatchString(s) {
		t.Fatalf("no pass after the terminal refused three reads:\n%s", s)
	}
}
