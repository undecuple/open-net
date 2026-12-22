package addlink

import (
	"strings"
	"testing"
)

func TestParseJoinAcceptsGoodLinks(t *testing.T) {
	for _, c := range []struct {
		link string
		want Join
	}{
		{"open-net://join?server=play.example.org&title=NPWR00860_00&room=7", Join{"play.example.org:36100", "NPWR00860_00", "7"}},
		{"open-net://join?server=play.example.org:36101&title=npwr00860_00&room=1", Join{"play.example.org:36101", "NPWR00860_00", "1"}},
		{"open-net://join?server=play.example.org%3A36101&title=SYNTHETIC&room=42", Join{"play.example.org:36101", "SYNTHETIC", "42"}},
		{"OPEN-NET://JOIN/?room=18446744073709551615&title=a-b_C&server=Play.Example.ORG.", Join{"play.example.org:36100", "A-B_C", "18446744073709551615"}},
		{"open-net://join?server=192.0.2.10:1&title=T&room=9", Join{"192.0.2.10:1", "T", "9"}},
		{"open-net://join?server=%5B2001:db8::1%5D:65535&title=T&room=9", Join{"[2001:db8::1]:65535", "T", "9"}},
		{"open-net://join?server=%5B2001:db8::1%5D&title=T&room=9", Join{"[2001:db8::1]:36100", "T", "9"}},
		{"open-net://join?server=2001:DB8:0::1&title=T&room=9", Join{"[2001:db8::1]:36100", "T", "9"}},
		{"open-net://join?server=localhost&title=" + strings.Repeat("Z", 12) + "&room=10", Join{"localhost:36100", strings.Repeat("Z", 12), "10"}},
	} {
		got, err := ParseJoin(c.link)
		if err != nil || got != c.want {
			t.Errorf("ParseJoin(%q) = %+v, %v; want %+v", c.link, got, err, c.want)
			continue
		}
		if err := CheckJoin(got); err != nil {
			t.Errorf("CheckJoin(%+v) after ParseJoin(%q): %v", got, c.link, err)
		}
		if again, err := ParseJoin(got.Link()); err != nil || again != got {
			t.Errorf("ParseJoin(Link()) of %+v = %+v, %v", got, again, err)
		}
		if Action(c.link) != "join" {
			t.Errorf("Action(%q) = %q", c.link, Action(c.link))
		}
	}
}

func TestParseJoinRefusesBadLinks(t *testing.T) {
	const good = "open-net://join?server=play.example.org&title=NPWR00860_00&room=7"
	if _, err := ParseJoin(good); err != nil {
		t.Fatal(err)
	}
	// The good link made too long by empty "&" separators, which the query
	// parser skips: the length check is the only reason to refuse it.
	padded := func(n int) string { return good + strings.Repeat("&", n-len(good)) }
	if got, err := ParseJoin(padded(MaxLinkBytes)); err != nil || got.Room != "7" {
		t.Fatalf("link at the length limit: %+v, %v", got, err)
	}
	if _, err := ParseJoin(padded(MaxLinkBytes + 1)); err == nil || err.Error() != "the link is too long" {
		t.Fatalf("long link: %v, want \"the link is too long\"", err)
	}
	for _, link := range []string{
		// Not a join link, or not one in the shared form.
		"",
		"https://play.example.org/?server=play.example.org&title=T&room=1",
		"open-net://add?server=play.example.org",
		"open-net://add?server=play.example.org&title=T&room=1",
		"open-net://joinx?server=play.example.org&title=T&room=1",
		"open-net://launch?server=play.example.org&title=T&room=1",
		"open-net:join?server=play.example.org&title=T&room=1",
		"open-net://join/x?server=play.example.org&title=T&room=1",
		"open-net://user@join?server=play.example.org&title=T&room=1",
		"open-net://join:80?server=play.example.org&title=T&room=1",
		good + "#x",
		good + " ",
		"open-net://join?server=play.example.org&title=T&room=1\t",
		// Missing, repeated, empty and extra settings.
		"open-net://join",
		"open-net://join?",
		"open-net://join?server=play.example.org&title=T",
		"open-net://join?server=play.example.org&room=1",
		"open-net://join?title=T&room=1",
		"open-net://join?server=&title=T&room=1",
		"open-net://join?server=play.example.org&title=&room=1",
		"open-net://join?server=play.example.org&title=T&room=",
		good + "&room=8",
		good + "&title=OTHER",
		good + "&server=other.example.org",
		good + "&port=36100",
		good + "&name=Friends",
		good + "&exec=x",
		good + "&launch=1",
		"open-net://join?server=play.example.org;title=T&room=1",
		// Bad servers: the add link's host rules, with an optional port.
		"open-net://join?server=play.example.org:0&title=T&room=1",
		"open-net://join?server=play.example.org:65536&title=T&room=1",
		"open-net://join?server=play.example.org:036100&title=T&room=1",
		"open-net://join?server=play.example.org:&title=T&room=1",
		"open-net://join?server=play.example.org:%2B80&title=T&room=1",
		"open-net://join?server=play.example.org:1:2&title=T&room=1",
		"open-net://join?server=user%40play.example.org&title=T&room=1",
		"open-net://join?server=play.example.org%2Fpath&title=T&room=1",
		"open-net://join?server=127.1&title=T&room=1",
		"open-net://join?server=0x7f000001:1&title=T&room=1",
		"open-net://join?server=%5B192.0.2.1%5D:1&title=T&room=1",
		"open-net://join?server=%5B2001:db8::1%5D:&title=T&room=1",
		"open-net://join?server=%5B2001:db8::1%5Dx&title=T&room=1",
		"open-net://join?server=%5Bfe80::1%25eth0%5D:1&title=T&room=1",
		"open-net://join?server=play.example.org%00&title=T&room=1",
		// Bad titles.
		"open-net://join?server=play.example.org&title=" + strings.Repeat("A", 13) + "&room=1",
		"open-net://join?server=play.example.org&title=NPWR+00860&room=1",
		"open-net://join?server=play.example.org&title=NPWR.00860&room=1",
		"open-net://join?server=play.example.org&title=%C3%A9&room=1",
		"open-net://join?server=play.example.org&title=T%0A&room=1",
		"open-net://join?server=play.example.org&title=%3Cscript%3E&room=1",
		"open-net://join?server=play.example.org&title=T%22onload%3D&room=1",
		// Bad rooms.
		"open-net://join?server=play.example.org&title=T&room=0",
		"open-net://join?server=play.example.org&title=T&room=07",
		"open-net://join?server=play.example.org&title=T&room=-1",
		"open-net://join?server=play.example.org&title=T&room=%2B1",
		"open-net://join?server=play.example.org&title=T&room=0x10",
		"open-net://join?server=play.example.org&title=T&room=1e3",
		"open-net://join?server=play.example.org&title=T&room=1.0",
		"open-net://join?server=play.example.org&title=T&room=18446744073709551616",
		"open-net://join?server=play.example.org&title=T&room=" + strings.Repeat("9", 21),
		"open-net://join?server=play.example.org&title=T&room=1%3B+rm+-rf",
		"open-net://join?server=play.example.org&title=T&room=%EF%BC%91",
		// Too long.
		padded(MaxLinkBytes + 1),
	} {
		if got, err := ParseJoin(link); err == nil {
			t.Errorf("ParseJoin(%q) = %+v, want an error", link, got)
		}
	}
}

func TestJoinAndAddStaySeparate(t *testing.T) {
	if _, err := Parse("open-net://join?server=play.example.org&title=T&room=1"); err == nil || !strings.Contains(err.Error(), "join link") {
		t.Errorf("Parse of a join link: %v", err)
	}
	if _, err := ParseJoin("open-net://add?server=play.example.org"); err == nil || !strings.Contains(err.Error(), "add link") {
		t.Errorf("ParseJoin of an add link: %v", err)
	}
	if _, err := ParseJoin("open-net://connect?server=play.example.org"); err == nil || !strings.Contains(err.Error(), "only add and join") {
		t.Errorf("ParseJoin of another action: %v", err)
	}
	for s, want := range map[string]string{"open-net://add?server=x.example": "add", "open-net://JOIN?x=1": "join", "open-net://connect?x=1": "", "open-net://join#x": "", "https://join": "", "open-net://join/x": ""} {
		if got := Action(s); got != want {
			t.Errorf("Action(%q) = %q, want %q", s, got, want)
		}
	}
	for _, j := range []Join{{}, {"play.example.org", "T", "1"}, {"Play.example.org:36100", "T", "1"}, {"play.example.org:36100", "t", "1"}, {"play.example.org:36100", "T", "01"}, {"play.example.org:36100", "T", "0"}, {"play.example.org:36100", "", "1"}} {
		if CheckJoin(j) == nil {
			t.Errorf("CheckJoin(%+v) accepted a request ParseJoin never returns", j)
		}
	}
	if got := (Join{"[::1]:36100", "T", "1"}).Link(); got != "open-net://join?server=%5B%3A%3A1%5D%3A36100&title=T&room=1" {
		t.Errorf("Link() = %q", got)
	}
}
