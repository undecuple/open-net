package webui

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// RFC 9110 section 15.5.6: a 405 carries Allow, the methods the resource does support. Section 15.5.16: a request in a
// media type the resource does not take is 415, not 405 or 400. docs/standards.md lists both rows for the web UI.
func TestMethodAndMediaTypeAnswers(t *testing.T) {
	f := serveUI(t)
	cases := []struct {
		method, path, kind string
		auth               bool
		want               int
		allow              string
	}{
		{"POST", "/", "", false, 405, "GET, HEAD"},
		{"PUT", "/app.css", "", false, 405, "GET, HEAD"},
		{"DELETE", "/app.js", "", false, 405, "GET, HEAD"},
		{"GET", "/api/reopen", "", false, 405, "POST"},
		{"POST", "/api/reopen", "text/plain", false, 415, ""},
		{"GET", "/api/open", "", false, 405, "POST"},
		{"POST", "/api/open", "text/plain", false, 415, ""},
		{"HEAD", "/api/state", "", true, 405, "GET"},
		{"DELETE", "/api/state", "", true, 405, "GET"},
		{"GET", "/api/recent", "", true, 405, "POST"},
		{"PUT", "/api/recent", "application/json", true, 405, "POST"},
		{"POST", "/api/recent", "text/plain", true, 415, ""},
		{"POST", "/api/recent", "", true, 415, ""},
	}
	c := &http.Client{Timeout: 8 * time.Second}
	for _, tc := range cases {
		req, _ := http.NewRequest(tc.method, f.origin+tc.path, strings.NewReader("{}"))
		req.Header.Set("Origin", f.origin)
		if tc.auth {
			req.Header.Set("Authorization", "Bearer "+f.token)
		}
		if tc.kind != "" {
			req.Header.Set("Content-Type", tc.kind)
		}
		res, err := c.Do(req)
		if err != nil {
			t.Fatal(tc.method, tc.path, err)
		}
		res.Body.Close()
		if res.StatusCode != tc.want {
			t.Errorf("%s %s (%q): status %d, want %d", tc.method, tc.path, tc.kind, res.StatusCode, tc.want)
		}
		if got := res.Header.Get("Allow"); got != tc.allow {
			t.Errorf("%s %s: Allow %q, want %q", tc.method, tc.path, got, tc.allow)
		}
	}
}
