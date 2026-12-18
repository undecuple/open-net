package webui

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/undecuple/open-net/app/internal/addlink"
	"github.com/undecuple/open-net/app/internal/host"
	"github.com/undecuple/open-net/app/internal/qr"
)

func TestBuildInviteLinkRoundTripsThroughTheParser(t *testing.T) {
	for _, c := range []struct{ bind, address, label, server, name string }{
		{"0.0.0.0:36100", "192.0.2.10", "", "192.0.2.10:36100", ""},
		{"0.0.0.0:36100", "192.0.2.10:36100", "Friends", "192.0.2.10:36100", "Friends"},
		{"[::]:37000", "[2001:db8::1]:37000", "", "[2001:db8::1]:37000", ""},
		{"[::]:37000", "2001:db8::1", "x y", "[2001:db8::1]:37000", "x y"},
		{"192.0.2.10:1", " Play.Example.org ", "Café", "play.example.org:1", "Café"},
	} {
		got, err := buildInviteLink(c.bind, c.address, c.label)
		if err != nil {
			t.Errorf("%+v: %v", c, err)
			continue
		}
		offer, err := addlink.Parse(got.Link)
		if err != nil || offer.Server != c.server || offer.Name != c.name || got.Server != c.server {
			t.Errorf("%+v: link %q parses to %+v, %v; answer server %q", c, got.Link, offer, err, got.Server)
		}
		if got.QR == "" || got.QRError != "" || !strings.HasPrefix(got.QR, "<svg ") {
			t.Errorf("%+v: no QR code: %q %q", c, got.QR, got.QRError)
		}
	}
}

func TestBuildInviteLinkRefusesWhatCannotBeAnInvite(t *testing.T) {
	const (
		onlyHere  = "Your server listens only on this computer, so friends cannot reach it. Stop it and choose another listen address first."
		empty     = "Type the name or address friends will use."
		local     = "No invite link can be made: friends cannot reach localhost. Use an address other computers can reach."
		noReach   = "No invite link can be made: friends cannot reach that address. Use one other computers can reach, not a loopback, link-local, multicast or unspecified one."
		notHost   = "No invite link can be made: the server is not a host name or an IP address"
		badListen = "The listen address is not host:port"
	)
	for _, c := range []struct{ bind, address, label, want string }{
		{"127.0.0.1:36100", "play.example.org", "", onlyHere},
		{"[::1]:36100", "play.example.org", "Friends", onlyHere},
		{"localhost:36100", "", "", onlyHere},
		{"0.0.0.0:36100", "", "", empty},
		{"0.0.0.0:36100", " \t", "", empty},
		{"0.0.0.0:36100", ":36100", "", empty},
		{"0.0.0.0:36100", "127.0.0.1", "", noReach},
		{"0.0.0.0:36100", "localhost", "", local},
		{"0.0.0.0:36100", "0.0.0.0", "", noReach},
		{"0.0.0.0:36100", "[::]:36100", "", noReach},
		{"0.0.0.0:36100", "fe80::1", "", noReach},
		{"0.0.0.0:36100", "192.0.2.10:9", "", "An invite uses the host's own port, 36100. Leave the port out."},
		{"0.0.0.0:36100", "play.example.org/x?token=1", "", notHost},
		{"0.0.0.0:36100", "http://play.example.org", "", notHost}, // a pasted URL: nothing to say about a port
		{"0.0.0.0:36100", "open-net://add?server=x", "", notHost},
		{"0.0.0.0:36100", "play.example.org:", "", notHost},
		{"0.0.0.0:36100", "play.example.org&token=1", "", notHost},
		{"0.0.0.0:36100", "user@play.example.org", "", notHost},
		{"0.0.0.0:36100", "192.0.2.10", strings.Repeat("x", 65), "No invite link can be made: the label is longer than 64 characters"},
		{"0.0.0.0:36100", "192.0.2.10", "bad\nlabel", "No invite link can be made: the label has a character that cannot be shown"},
		{"0.0.0.0:36100", "192.0.2.10", "bad\xfflabel", "No invite link can be made: the label is not valid text"},
		{"nonsense", "192.0.2.10", "", badListen},
		{"0.0.0.0:x", "192.0.2.10", "", badListen},
	} {
		if got, err := buildInviteLink(c.bind, c.address, c.label); err == nil || err.Error() != c.want {
			t.Errorf("%q %q %q: got %+v, %v, want the refusal %q", c.bind, c.address, c.label, got, err, c.want)
		}
	}
}

func TestBuildInviteLinkNeverCarriesASecret(t *testing.T) {
	// A label that looks like settings is one escaped label.
	got, err := buildInviteLink("0.0.0.0:36100", "192.0.2.10", "a&token=abc&key=def&pass=ghi")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(got.Link, "&") != 2 {
		t.Fatalf("settings leaked into %q", got.Link)
	}
	offer, err := addlink.Parse(got.Link)
	if err != nil || offer.Name != "a&token=abc&key=def&pass=ghi" {
		t.Fatalf("%+v %v", offer, err)
	}
}

func TestBuildInviteLinkTooLongForQR(t *testing.T) {
	// 64 characters that each take 12 bytes once escaped: a valid label, a link of about 800 bytes.
	got, err := buildInviteLink("0.0.0.0:36100", "192.0.2.10", strings.Repeat("\U0001F600", 64))
	if err != nil {
		t.Fatal(err)
	}
	if got.QR != "" || got.QRError == "" || got.Link == "" {
		t.Fatalf("link %d bytes, QR %d bytes, error %q", len(got.Link), len(got.QR), got.QRError)
	}
	if len(got.Link) <= qr.Capacity(qr.L) {
		t.Fatalf("the link is only %d bytes, so this does not test the limit", len(got.Link))
	}
}

func TestInviteLinkRoute(t *testing.T) {
	f := serveUI(t)
	body := map[string]any{"address": "192.0.2.10", "name": "Friends"}
	callUI(t, f, "", "/api/host/invite-link", body, 401)
	callUI(t, f, f.nonce, "/api/host/invite-link", body, 401)
	callUI(t, f, f.token, "/api/host/invite-link", body, 403) // no workspace chosen yet
	saveRole(t, f, "play", nil)
	callUI(t, f, f.token, "/api/host/invite-link", body, 403)
	saveRole(t, f, "host", nil)
	if b := callUI(t, f, f.token, "/api/host/invite-link", body, 400); !strings.Contains(string(b), "Start your server before making an invite link") {
		t.Errorf("no running host: %s", b)
	}
	f.server.hostSnapshot = func() (host.View, string, string) {
		return host.View{Running: true, Address: "0.0.0.0:36100"}, "http://127.0.0.1:9", "/private/token-file"
	}
	callUI(t, f, f.token, "/api/host/invite-link", map[string]any{"address": "192.0.2.10", "extra": 1}, 400)
	callUI(t, f, f.token, "/api/host/invite-link", map[string]any{"address": "127.0.0.1"}, 400)
	callUI(t, f, f.token, "/api/host/invite-link", map[string]any{"address": "192.0.2.10", "name": "x&token=abc"}, 200)
	b := callUI(t, f, f.token, "/api/host/invite-link", body, 200)
	var got InviteLink
	if err := json.Unmarshal(b, &got); err != nil || got.Link != "open-net://add?server=192.0.2.10&port=36100&name=Friends" || got.Server != "192.0.2.10:36100" || got.QR == "" {
		t.Fatalf("%s %v", b, err)
	}
	for _, secret := range []string{"token-file", "private", "127.0.0.1:9"} {
		if strings.Contains(string(b), secret) {
			t.Errorf("the answer contains %q: %s", secret, b)
		}
	}
}

// A link too long for error correction level M still gets a code at level L; only a longer one gets none.
func TestBuildInviteLinkFallsBackToLevelL(t *testing.T) {
	got, err := buildInviteLink("0.0.0.0:36100", "play.example.org", "\u65e5\u672c\u8a9e\u306e\u30b5\u30fc\u30d0\u30fc")
	if err != nil || got.QR == "" || got.QRError != "" {
		t.Fatalf("a link of %d bytes: QR %d bytes, %q, %v, want a code", len(got.Link), len(got.QR), got.QRError, err)
	}
	if len(got.Link) <= qr.Capacity(qr.M) || len(got.Link) > qr.Capacity(qr.L) {
		t.Fatalf("the link is %d bytes, so this does not test the step from M to L", len(got.Link))
	}
}
