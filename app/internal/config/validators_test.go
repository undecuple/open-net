package config

import (
	"strings"
	"testing"
)

// The friend service origin is the one place a setting decides where the app sends the player's sign-in and friend
// data, so only a bare HTTPS origin may pass: no plain HTTP, no credentials, no path, query or fragment (found
// uncovered by `go test -cover`).
func TestSocialOriginAcceptsOnlyABareHTTPSOrigin(t *testing.T) {
	good := []string{
		"https://friends.example",
		"https://friends.example/",
		"https://friends.example:8443",
		"https://127.0.0.1:8443/",
		"https://[2001:db8::1]:443",
	}
	bad := map[string]string{
		"http://friends.example":         "plain HTTP",
		"HTTP://friends.example":         "plain HTTP, upper case",
		"ftp://friends.example":          "another scheme",
		"friends.example":                "no scheme",
		"//friends.example":              "no scheme, with slashes",
		"https://":                       "no host",
		"https:///path":                  "no host, a path",
		"https://:8443":                  "a port and no host",
		"https://u@friends.example":      "a user name",
		"https://u:p@friends.example":    "credentials",
		"https://friends.example/api":    "a path",
		"https://friends.example//":      "a double slash path",
		"https://friends.example/%2f":    "an escaped slash",
		"https://friends.example/?a=1":   "a query",
		"https://friends.example?":       "an empty query",
		"https://friends.example#top":    "a fragment",
		"https://friends.example#":       "an empty fragment",
		"https:friends.example":          "an opaque URL",
		"https://friends.example:99999x": "a bad port",
		"https://friends .example":       "a space in the host",
	}
	for _, v := range good {
		if err := (Settings{SocialOrigin: v}).Validate(); err != nil {
			t.Errorf("%q refused: %v", v, err)
		}
	}
	for v, why := range bad {
		err := Settings{SocialOrigin: v}.Validate()
		if err == nil {
			t.Errorf("%q accepted (%s)", v, why)
			continue
		}
		if !strings.Contains(err.Error(), "[social] origin") {
			t.Errorf("%q: the error does not name the key: %v", v, err)
		}
	}
}

// Every checker names the key it was applied to and refuses what its message says; the rest of this file is the set of
// small checkers that decide what a settings file or the web form may hold.
func TestCheckersRefuseWhatTheirMessagesSay(t *testing.T) {
	cases := []struct {
		name string
		set  func(string) Settings
		good []string
		bad  []string
	}{
		{"host address", func(v string) Settings { return Settings{HostAddress: v} },
			[]string{"127.0.0.1:36100", "[::1]:36100"},
			[]string{"localhost:36100", "127.0.0.1", "127.0.0.1:0", "127.0.0.1:65536", ":36100", "play.example.org:36100", "127.0.0.1:x"}},
		{"name", func(v string) Settings { return Settings{Name: v} },
			[]string{"abc", "alice_01", "A-b_9", "0123456789abcdef"},
			[]string{"ab", "0123456789abcdefg", "ali ce", "alice!", "ålice", "ali.ce"}},
	}
	for _, c := range cases {
		for _, v := range c.good {
			if err := c.set(v).Validate(); err != nil {
				t.Errorf("%s %q refused: %v", c.name, v, err)
			}
		}
		for _, v := range c.bad {
			if err := c.set(v).Validate(); err == nil {
				t.Errorf("%s %q accepted", c.name, v)
			}
		}
	}
	for v, want := range map[string]error{"": nil} { // an unset value is left to its default
		if err := (Settings{SocialOrigin: v}).Validate(); err != want {
			t.Errorf("an empty origin: %v", err)
		}
	}
}

// The contrast sums read a colour in either case; an upper case #RRGGBB must give the same ratio as lower case.
func TestContrastReadsUpperCaseHex(t *testing.T) {
	if lo, hi := Contrast("#336699", "#ffffff"), Contrast("#336699", "#FFFFFF"); lo != hi {
		t.Errorf("white in lower and upper case: %v and %v", lo, hi)
	}
	if lo, hi := Contrast("#abcdef", "#000000"), Contrast("#ABCDEF", "#000000"); lo != hi {
		t.Errorf("a colour in lower and upper case: %v and %v", lo, hi)
	}
	if got := Contrast("#000000", "#FFFFFF"); got < 20.9 || got > 21.1 {
		t.Errorf("black on white: %v, want 21", got)
	}
}
