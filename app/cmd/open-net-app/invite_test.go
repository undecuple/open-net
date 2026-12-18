package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/undecuple/open-net/app/internal/addlink"
)

func TestInviteCommandPrintsAParsableLink(t *testing.T) {
	var out, errs bytes.Buffer
	if code := run([]string{"invite", "-port", "36105", "-name", "Friends", "play.example.org"}, &out, &errs); code != 0 || errs.Len() != 0 {
		t.Fatalf("code %d, stderr %q", code, errs.String())
	}
	link := strings.TrimSuffix(out.String(), "\n")
	got, err := addlink.Parse(link)
	if err != nil || got != (addlink.Offer{Server: "play.example.org:36105", Name: "Friends"}) {
		t.Fatalf("%q parses to %+v, %v", link, got, err)
	}
	for _, secret := range []string{"token", "key", "pass"} {
		if strings.Contains(link, secret) {
			t.Errorf("the link mentions %q: %s", secret, link)
		}
	}
}

func TestInviteCommandQRAndSVG(t *testing.T) {
	var out, errs bytes.Buffer
	if code := run([]string{"invite", "-qr", "192.0.2.10"}, &out, &errs); code != 0 {
		t.Fatalf("code %d, stderr %q", code, errs.String())
	}
	lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	if lines[0] != "open-net://add?server=192.0.2.10&port=36100" || len(lines) < 10 || !strings.HasPrefix(lines[1], "\x1b[30;47m") {
		t.Fatalf("unexpected output: %.200q", out.String())
	}
	out.Reset()
	if code := run([]string{"invite", "-svg", "192.0.2.10"}, &out, &errs); code != 0 || !strings.HasPrefix(out.String(), "<svg ") || strings.Contains(out.String(), "open-net://") {
		t.Fatalf("code %d, output %.100q", code, out.String())
	}
}

func TestInviteCommandRefusesWhatIsNotAnInvite(t *testing.T) {
	for _, args := range [][]string{
		{"invite"},
		{"invite", "a.example.org", "b.example.org"},
		{"invite", "-qr", "-svg", "play.example.org"},
		{"invite", "127.0.0.1"},
		{"invite", "localhost"},
		{"invite", "0.0.0.0"},
		{"invite", "play.example.org/x?token=1"},
		{"invite", "-port", "0", "play.example.org"},
		{"invite", "-port", "65536", "play.example.org"},
		{"invite", "-name", "bad\nname", "play.example.org"},
		{"invite", "-name", strings.Repeat("x", 65), "play.example.org"},
		{"invite", "-token", "abc", "play.example.org"},
	} {
		var out, errs bytes.Buffer
		if code := run(args, &out, &errs); code == 0 || out.Len() != 0 || errs.Len() == 0 {
			t.Errorf("run%q code %d stdout %q stderr %q", args, code, out.String(), errs.String())
		}
	}
	// The label is -name here and Label on the Host page, so its refusals say label.
	for _, c := range []struct{ name, host, want string }{
		{"bad\nname", "play.example.org", "the label has a character that cannot be shown"},
		{strings.Repeat("x", 65), "play.example.org", "the label is longer than 64 characters"},
		{"bad\xffname", "play.example.org", "the label is not valid text"},
		{"", "localhost", "friends cannot reach localhost. Use an address other computers can reach."},
		{"", "127.0.0.1", "friends cannot reach that address. Use one other computers can reach, not a loopback, link-local, multicast or unspecified one."},
	} {
		var out, errs bytes.Buffer
		if code := run([]string{"invite", "-name", c.name, c.host}, &out, &errs); code != 1 || errs.String() != "open-net-app invite: "+c.want+"\n" {
			t.Errorf("invite -name %q %s: code %d, stderr %q, want %q", c.name, c.host, code, errs.String(), c.want)
		}
	}
}

// HOST:PORT is how the app shows an address, so the refusal says where the port goes.
func TestInviteCommandPointsAPortToItsFlag(t *testing.T) {
	for _, host := range []string{"play.example.org:36100", "192.0.2.10:9", "[2001:db8::10]:36100"} {
		var out, errs bytes.Buffer
		if code := run([]string{"invite", host}, &out, &errs); code != 2 || out.Len() != 0 || errs.String() != "open-net-app invite: give the port with -port, not in HOST\n" {
			t.Errorf("invite %s: code %d stdout %q stderr %q", host, code, out.String(), errs.String())
		}
	}
}

// A pasted URL is not a port mistake, and an empty HOST is no HOST.
func TestInviteCommandNamesAWrongHost(t *testing.T) {
	const usage = "open-net-app invite: want one HOST (a name or IP address that other computers can reach) and at most one of -qr and -svg\n"
	for _, c := range []struct {
		host string
		code int
		want string
	}{
		{"http://play.example.org", 1, "open-net-app invite: the server is not a host name or an IP address\n"},
		{"play.example.org:", 1, "open-net-app invite: the server is not a host name or an IP address\n"},
		{"", 2, usage},
		{" ", 2, usage},
	} {
		var out, errs bytes.Buffer
		if code := run([]string{"invite", c.host}, &out, &errs); code != c.code || out.Len() != 0 || errs.String() != c.want {
			t.Errorf("invite %q: code %d stdout %q stderr %q, want code %d and %q", c.host, code, out.String(), errs.String(), c.code, c.want)
		}
	}
}

// A link over level M's size still gets a code at level L.
func TestInviteCommandFallsBackToLevelL(t *testing.T) {
	for _, flag := range []string{"-qr", "-svg"} {
		var out, errs bytes.Buffer
		if code := run([]string{"invite", flag, "-name", "\u65e5\u672c\u8a9e\u306e\u30b5\u30fc\u30d0\u30fc", "play.example.org"}, &out, &errs); code != 0 || errs.Len() != 0 || out.Len() < 1000 {
			t.Errorf("%s: code %d, %d bytes, stderr %q, want a code", flag, code, out.Len(), errs.String())
		}
	}
}

func TestInviteCommandTooLongForQR(t *testing.T) {
	var out, errs bytes.Buffer
	name := strings.Repeat("\U0001F600", 64)
	if code := run([]string{"invite", "-svg", "-name", name, "play.example.org"}, &out, &errs); code != 1 || !strings.Contains(errs.String(), "too much data") || out.Len() != 0 {
		t.Fatalf("code %d stdout %.60q stderr %q", code, out.String(), errs.String())
	}
}
