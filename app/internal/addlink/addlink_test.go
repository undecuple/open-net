package addlink

import (
	"strings"
	"testing"
)

func TestParseAcceptsGoodLinks(t *testing.T) {
	for _, c := range []struct {
		link string
		want Offer
	}{
		{"open-net://add?server=play.example.org", Offer{"play.example.org:36100", ""}},
		{"open-net://add?server=play.example.org&port=36100", Offer{"play.example.org:36100", ""}},
		{"open-net://add?server=play.example.org&port=1&name=Friends", Offer{"play.example.org:1", "Friends"}},
		{"open-net://add/?server=play.example.org&port=65535", Offer{"play.example.org:65535", ""}},
		{"OPEN-NET://ADD?server=Play.Example.ORG.", Offer{"play.example.org:36100", ""}},
		{"open-net://add?name=Friends%27+server&server=play.example.org", Offer{"play.example.org:36100", "Friends' server"}},
		{"open-net://add?server=play.example.org&name=%20%20Caf%C3%A9%20", Offer{"play.example.org:36100", "Café"}},
		{"open-net://add?server=play.example.org&name=", Offer{"play.example.org:36100", ""}},
		{"open-net://add?server=192.0.2.10&port=36101", Offer{"192.0.2.10:36101", ""}},
		{"open-net://add?server=%5B2001:db8::1%5D", Offer{"[2001:db8::1]:36100", ""}},
		{"open-net://add?server=2001:DB8:0::1", Offer{"[2001:db8::1]:36100", ""}},
		{"open-net://add?server=localhost", Offer{"localhost:36100", ""}},
		{"open-net://add?server=a-b.c1.example", Offer{"a-b.c1.example:36100", ""}},
		{"open-net://add?server=1.2.example.org", Offer{"1.2.example.org:36100", ""}},
		{"open-net://add?server=0.example.org", Offer{"0.example.org:36100", ""}},
		{"open-net://add?server=99999999999999999999.example.org", Offer{"99999999999999999999.example.org:36100", ""}},
		{"open-net://add?server=0xbox.example.org", Offer{"0xbox.example.org:36100", ""}},
		{"open-net://add?server=play.example.org&name=" + strings.Repeat("x", 64), Offer{"play.example.org:36100", strings.Repeat("x", 64)}},
	} {
		got, err := Parse(c.link)
		if err != nil || got != c.want {
			t.Errorf("Parse(%q) = %+v, %v; want %+v", c.link, got, err, c.want)
			continue
		}
		if err := Check(got); err != nil {
			t.Errorf("Check(%+v) after Parse(%q): %v", got, c.link, err)
		}
		if again, err := Parse(got.Link()); err != nil || again != got {
			t.Errorf("Parse(Link()) of %+v = %+v, %v", got, again, err)
		}
	}
}

func TestParseRefusesHostileLinks(t *testing.T) {
	// A valid link made too long by spaces ("+") that Name would trim from the
	// label: the length check is the only reason to refuse it.
	padded := func(n int) string {
		link := "open-net://add?server=play.example.org&name=Synthetic"
		return link + strings.Repeat("+", n-len(link))
	}
	long := padded(MaxLinkBytes + 1)
	if got, err := Parse(padded(MaxLinkBytes)); err != nil || got.Name != "Synthetic" {
		t.Fatalf("link at the length limit: %+v, %v", got, err)
	}
	if _, err := Parse(long); err == nil || err.Error() != "the link is too long" {
		t.Fatalf("long link: %v, want \"the link is too long\"", err)
	}
	for _, link := range []string{
		"",
		"play.example.org",
		"https://play.example.org/",
		"open-net:",
		"open-netx://add?server=play.example.org",
		"open-net://join?server=play.example.org",
		"open-net://connect?server=play.example.org",
		"open-net://settings?server=play.example.org",
		"open-net://add.example?server=play.example.org",
		"open-net:add?server=play.example.org",
		"open-net:///add?server=play.example.org",
		"open-net://add/x?server=play.example.org",
		"open-net://add/..%2F?server=play.example.org",
		"open-net://user@add?server=play.example.org",
		"open-net://user:pw@add?server=play.example.org",
		"open-net://add:80?server=play.example.org",
		"open-net://add?server=play.example.org#x",
		"open-net://add?server=play.example.org#",
		"open-net://add",
		"open-net://add?",
		"open-net://add?server=",
		"open-net://add?server=play.example.org&server=other.example.org",
		"open-net://add?server=play.example.org&port=1&port=2",
		"open-net://add?server=play.example.org&join=1",
		"open-net://add?server=play.example.org&status_url=https://x.example/",
		"open-net://add?server=play.example.org;port=1",
		"open-net://add?server=play.example.org&name=a%ZZ",
		"open-net://add?server=play.example.org:36100",
		"open-net://add?server=play.example.org/path",
		"open-net://add?server=play.example.org%2Fpath",
		"open-net://add?server=user%40play.example.org",
		"open-net://add?server=play.example.org%00",
		"open-net://add?server=play.example.org%0A",
		"open-net://add?server=play_example.org",
		"open-net://add?server=-play.example.org",
		"open-net://add?server=play-.example.org",
		"open-net://add?server=play..example.org",
		"open-net://add?server=.",
		"open-net://add?server=" + strings.Repeat("a", 64) + ".example",
		"open-net://add?server=" + strings.Repeat("abcdefghi.", 26) + "example",
		"open-net://add?server=127.1",
		"open-net://add?server=0x7f.0.0.1",
		"open-net://add?server=2130706433",
		"open-net://add?server=010.0.0.1",
		"open-net://add?server=0x7f000001",
		"open-net://add?server=0X7F000001",
		"open-net://add?server=127.0.0.0x1",
		"open-net://add?server=127.0.0.0X1",
		"open-net://add?server=0x7f.1",
		"open-net://add?server=0x7f.0x0.0x0.0x1",
		"open-net://add?server=0x7fffffffffffffffffff",
		"open-net://add?server=0o17700000001",
		"open-net://add?server=0b1.example.org",
		"open-net://add?server=0x1f.example.org",
		"open-net://add?server=017.example.org",
		"open-net://add?server=0xffffffffffffffffffff.example.org",
		"open-net://add?server=play.1example",
		"open-net://add?server=%5B192.0.2.1%5D",
		"open-net://add?server=fe80::1%25eth0",
		"open-net://add?server=%5Bplay.example.org%5D",
		"open-net://add?server=p%C3%A4y.example.org",
		"open-net://add?server=xn--pay-0na.example.org%E2%80%AE",
		"open-net://add?server=play.example.org&port=0",
		"open-net://add?server=play.example.org&port=65536",
		"open-net://add?server=play.example.org&port=036100",
		"open-net://add?server=play.example.org&port=%2B80",
		"open-net://add?server=play.example.org&port=-1",
		"open-net://add?server=play.example.org&port=",
		"open-net://add?server=play.example.org&port=99999999999999999999",
		"open-net://add?server=play.example.org&port=80x",
		"open-net://add?server=play.example.org&name=" + strings.Repeat("x", 65),
		"open-net://add?server=play.example.org&name=a%0Ab",
		"open-net://add?server=play.example.org&name=a%1Bb",
		"open-net://add?server=play.example.org&name=%E2%80%AEevil",
		"open-net://add?server=play.example.org&name=%E2%81%A6x",
		"open-net://add?server=play.example.org&name=a%C2%A0b",
		"open-net://add?server=play.example.org&name=%FF",
		"open-net://add?server=play.example.org&name=a b",
		"open-net://add?server=play.example.org&name=café",
		"open-net://add?server=play.example.org\t",
		" open-net://add?server=play.example.org",
		long,
	} {
		if got, err := Parse(link); err == nil {
			t.Errorf("Parse(%q) = %+v, want an error", link, got)
		}
	}
}

func TestIsLinkAndCheck(t *testing.T) {
	for s, want := range map[string]bool{"open-net://add?server=x.example": true, "OPEN-NET:x": true, "RE-PSN:x": true, "open-net": false, "open-net-app": false, "--browser": false, "ui": false} {
		if IsLink(s) != want {
			t.Errorf("IsLink(%q) != %v", s, want)
		}
	}
	for _, o := range []Offer{{}, {"play.example.org", ""}, {"Play.example.org:36100", ""}, {"play.example.org:036100", ""}, {"play.example.org:1", " x"}, {"play.example.org:1", "a\nb"}, {"0:0::1:1", ""}} {
		if Check(o) == nil {
			t.Errorf("Check(%+v) accepted an offer Parse never returns", o)
		}
	}
	if err := Check(Offer{"[::1]:36100", "Local"}); err != nil {
		t.Errorf("Check of a normal IPv6 offer: %v", err)
	}
}

// TestOldSchemeStillReads: links posted before the open-net rename use re-psn://; they still read, until 1.0.
func TestOldSchemeStillReads(t *testing.T) {
	if got, err := Parse("re-psn://add?server=Play.Example.ORG."); err != nil || got != (Offer{"play.example.org:36100", ""}) {
		t.Fatalf("old add link: %+v %v", got, err)
	}
	if got, err := ParseJoin("RE-PSN://join?server=play.example.org&title=NPWR00860_00&room=7"); err != nil || got.Room != "7" {
		t.Fatalf("old join link: %+v %v", got, err)
	}
	if !IsLink("re-psn:x") || !IsLink("open-net:x") || IsLink("re-psnx:") {
		t.Fatal("IsLink")
	}
}
