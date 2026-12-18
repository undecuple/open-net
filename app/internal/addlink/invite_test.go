package addlink

import (
	"net"
	"net/netip"
	"strconv"
	"strings"
	"testing"
)

func TestInviteRoundTrip(t *testing.T) {
	for _, c := range []struct {
		host  string
		port  int
		label string
		want  string
	}{
		{"play.example.org", 36100, "", "open-net://add?server=play.example.org&port=36100"},
		{"Play.Example.ORG.", 1, "Friends", "open-net://add?server=play.example.org&port=1&name=Friends"},
		{"192.0.2.10", 65535, "Café night", "open-net://add?server=192.0.2.10&port=65535&name=Caf%C3%A9+night"},
		{"2001:db8::1", 36100, "", "open-net://add?server=2001%3Adb8%3A%3A1&port=36100"},
		{"[2001:db8::1]", 36100, "x", "open-net://add?server=2001%3Adb8%3A%3A1&port=36100&name=x"},
		{"198.51.100.5", 36100, "  padded  ", "open-net://add?server=198.51.100.5&port=36100&name=padded"},
	} {
		link, err := Invite(c.host, c.port, c.label)
		if err != nil || link != c.want {
			t.Errorf("Invite(%q, %d, %q) = %q, %v; want %q", c.host, c.port, c.label, link, err, c.want)
			continue
		}
		got, err := Parse(link)
		if err != nil {
			t.Errorf("Parse(%q): %v", link, err)
			continue
		}
		wantServer := net.JoinHostPort(strings.Trim(strings.ToLower(strings.TrimSuffix(c.host, ".")), "[]"), strconv.Itoa(c.port))
		if got.Name != strings.TrimSpace(c.label) || got.Server != wantServer {
			t.Errorf("Parse(%q) = %+v; want server %q name %q", link, got, wantServer, strings.TrimSpace(c.label))
		}
		if err := Check(got); err != nil {
			t.Errorf("Check(%+v): %v", got, err)
		}
		if again, err := VerifyInvite(link); err != nil || again != got {
			t.Errorf("VerifyInvite(%q) = %+v, %v; want %+v", link, again, err, got)
		}
	}
}

func TestInviteServerAndNameSurviveParse(t *testing.T) {
	link, err := Invite("play.example.org", 36105, "Friends' server")
	if err != nil {
		t.Fatal(err)
	}
	got, err := Parse(link)
	if err != nil || got != (Offer{Server: "play.example.org:36105", Name: "Friends' server"}) {
		t.Fatalf("Parse(%q) = %+v, %v", link, got, err)
	}
}

func TestInviteLabelCannotSmuggleSettings(t *testing.T) {
	// A label that looks like more settings stays one escaped label, and the parser reads it back as the same text.
	label := "x&token=abc&key=def&pass=ghi"
	link, err := Invite("play.example.org", 36100, label)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(link, "&") != 2 || strings.Contains(link, "&token") || strings.Contains(link, "&key") || strings.Contains(link, "&pass") {
		t.Fatalf("a setting leaked into the link: %q", link)
	}
	got, err := Parse(link)
	if err != nil || got.Name != label {
		t.Fatalf("Parse(%q) = %+v, %v", link, got, err)
	}
}

func TestVerifyInviteRefusesExtraFields(t *testing.T) {
	base := "open-net://add?server=play.example.org&port=36100"
	for _, extra := range []string{
		"&token=abc", "&key=abc", "&pass=abc", "&password=abc", "&secret=abc", "&auth=abc", "&room=1", "&title=NPWR00860_00",
		"&unknown=1", "&=x", "&token", "&Token=abc", "&name=ok&token=abc", "&port=36100", "&server=other.example.org",
	} {
		if _, err := VerifyInvite(base + extra); err == nil {
			t.Errorf("VerifyInvite(%q) accepted an extra field", base+extra)
		}
		if _, err := Parse(base + extra); err == nil {
			t.Errorf("Parse(%q) accepted an extra field", base+extra)
		}
	}
	if _, err := VerifyInvite(base); err != nil {
		t.Errorf("VerifyInvite(%q): %v", base, err)
	}
}

func TestVerifyInviteRefusesNonCanonicalAndLocalLinks(t *testing.T) {
	for _, link := range []string{
		"open-net://add?port=36100&server=play.example.org",       // reordered
		"OPEN-NET://ADD?server=play.example.org&port=36100",       // upper case scheme
		"open-net://add?server=play.example.org",                  // port left out
		"open-net://add?server=Play.Example.org&port=36100",       // upper case host
		"open-net://add?server=play.example.org&port=36100&name=", // empty label
		"re-psn://add?server=play.example.org&port=36100",         // old scheme
		"open-net://add?server=127.0.0.1&port=36100",
		"open-net://add?server=localhost&port=36100",
		"open-net://add?server=0.0.0.0&port=36100",
		"open-net://join?server=play.example.org&title=NPWR00860_00&room=1",
		"",
	} {
		_, err := VerifyInvite(link)
		if err == nil {
			t.Errorf("VerifyInvite(%q) accepted a link that is not an invite in normal form", link)
		}
	}
}

func TestVerifyInviteAcceptsCanonicalSpaceInLabel(t *testing.T) {
	o, err := VerifyInvite("open-net://add?server=play.example.org&port=36100&name=a+b")
	if err != nil || o.Name != "a b" {
		t.Fatalf("VerifyInvite = %+v, %v", o, err)
	}
}

func TestInviteRefusesHostileInput(t *testing.T) {
	for _, c := range []struct {
		host  string
		port  int
		label string
	}{
		{"", 36100, ""},
		{"play.example.org/path", 36100, ""},
		{"play.example.org?token=x", 36100, ""},
		{"user@play.example.org", 36100, ""},
		{"play.example.org:36100", 36100, ""},
		{"play example.org", 36100, ""},
		{"play.example.org\n", 36100, ""},
		{"play_example.org", 36100, ""},
		{"-bad.example.org", 36100, ""},
		{"127.1", 36100, ""},
		{"2130706433", 36100, ""},
		{"0x7f000001", 36100, ""},
		{"010.0.0.1", 36100, ""},
		{"fe80::1%eth0", 36100, ""},
		{"fe80::1", 36100, ""},
		{"169.254.1.1", 36100, ""},
		{"127.0.0.1", 36100, ""},
		{"::1", 36100, ""},
		{"0.0.0.0", 36100, ""},
		{"::", 36100, ""},
		{"224.0.0.1", 36100, ""},
		{"localhost", 36100, ""},
		{"app.localhost", 36100, ""},
		{strings.Repeat("a", 64) + ".example.org", 36100, ""},
		{"play.example.org", 0, ""},
		{"play.example.org", -1, ""},
		{"play.example.org", 65536, ""},
		{"play.example.org", 36100, strings.Repeat("x", 65)},
		{"play.example.org", 36100, "bad\x00name"},
		{"play.example.org", 36100, "bad\nname"},
		{"play.example.org", 36100, "\xff\xfe"},
		{"play.example.org", 36100, "rtl‮text"},
	} {
		if link, err := Invite(c.host, c.port, c.label); err == nil {
			t.Errorf("Invite(%q, %d, %q) = %q; want an error", c.host, c.port, c.label, link)
		}
	}
}

// Addresses that no friend can reach, in the spellings a hosts file or an address calculator gives, are refused as such.
func TestInviteRefusesAddressesNobodyElseReaches(t *testing.T) {
	const (
		local   = "friends cannot reach localhost. Use an address other computers can reach."
		noReach = "friends cannot reach that address. Use one other computers can reach, not a loopback, link-local, multicast or unspecified one."
	)
	for host, want := range map[string]string{
		"localhost": local, "LOCALHOST.": local, "app.localhost": local, "localhost.localdomain": local, "localhost6": local,
		"localhost6.localdomain6": local, "ip6-localhost": local, "ip6-loopback": local,
		"127.0.0.1": noReach, "::1": noReach, "::ffff:127.0.0.1": noReach, "::127.0.0.1": noReach, "64:ff9b::127.0.0.1": noReach,
		"0.0.0.0": noReach, "0.1.2.3": noReach, "::": noReach, "169.254.1.1": noReach, "fe80::1": noReach, "224.0.0.1": noReach, "ff02::1": noReach,
		"240.0.0.1": noReach, "255.255.255.255": noReach, "64:ff9b::240.0.0.1": noReach,
	} {
		if link, err := Invite(host, 36100, ""); err == nil || err.Error() != want {
			t.Errorf("Invite(%q) = %q, %v, want the refusal %q", host, link, err, want)
		}
	}
	reached := []string{"192.0.2.10", "2001:db8::10", "fd00::5", "64:ff9b::192.0.2.10", "239.example.org", "localhost.example.org", "mylocalhost"}
	// Friends on the same network or VPN use private and shared addresses, so those make a link too.
	for _, b := range [][4]byte{{10, 1, 2, 3}, {172, 16, 4, 4}, {192, 168, 0, 9}, {100, 64, 0, 1}} {
		reached = append(reached, netip.AddrFrom4(b).String())
	}
	for _, host := range reached {
		if _, err := Invite(host, 36100, ""); err != nil {
			t.Errorf("Invite(%q): %v, want a link", host, err)
		}
	}
}
