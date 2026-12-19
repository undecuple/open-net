// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"context"
	"net"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// Exercise the Python client's AUTH and room calls on real connections. Only
// the fixture handles UDP. Passes travel over stdin, never in the command line.
func TestPythonClientAuthRelay(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 unavailable")
	}
	p := newPassTool(t)
	s, addr := startConnectServer(t, p, true)
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	both := func(sub string) string {
		c := connectClaims(now, sub)
		c["scope"] = []string{"connect", "relay"}
		return p.pass(c)
	}
	passes := []string{both("github:1"), both("github:2"), p.pass(connectClaims(now, "github:2"))}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, python, "-I", "-B", "testdata/python_auth_relay.py", port)
	cmd.Stdin = strings.NewReader(strings.Join(passes, "\n") + "\n")
	// The fixture writes only fixed progress labels to stdout. Keep stderr private.
	if stages, err := cmd.Output(); err != nil {
		t.Fatalf("Python client sign-in and relay: %v (stages: %s)", err, stages)
	}
	waitUDPCount(t, &s.udpDrops.relayNoPass, 2)
	waitUDPCount(t, &s.relayedDatagrams, 4)
	waitCounters(t, s)
}
