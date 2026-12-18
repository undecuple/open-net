package framework

import "testing"

// The friend client builds each request as origin + "/v1/" + op, so an origin with anything after the host and port
// (an empty fragment included, which url.Parse drops) would send every call to the wrong place; found by the cover run.
func TestValidOriginIsABareHTTPSOrigin(t *testing.T) {
	for _, v := range []string{"https://friends.example", "https://friends.example/", "https://127.0.0.1:8443", "https://[2001:db8::1]:8443/"} {
		if !validOrigin(v) {
			t.Errorf("%q refused", v)
		}
	}
	for _, v := range []string{
		"", "http://friends.example", "friends.example", "https://", "https://:8443",
		"https://u@friends.example", "https://friends.example/v1", "https://friends.example?", "https://friends.example?a=1",
		"https://friends.example#", "https://friends.example#a", "https://friends.example/#", "https://friends.example\n",
		"https://friends.example ", "https:friends.example",
	} {
		if validOrigin(v) {
			t.Errorf("%q accepted", v)
		}
	}
}
