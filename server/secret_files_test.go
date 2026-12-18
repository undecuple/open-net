//go:build unix

package main

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The two readers of secret-adjacent files (pass keys and revoke lists, admin tokens) refuse a file that is missing,
// unreadable, the wrong type, too large, or open to group or others, and their errors name the file and never its
// content. Their error returns were found uncovered by `go test -cover`.
func TestSecretFileReadersRefuseWhatTheyShould(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string, mode os.FileMode) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(p, mode); err != nil {
			t.Fatal(err)
		}
		return p
	}
	const secret = "SECRET-TOKEN-CONTENT"
	readers := map[string]func(string, int64) ([]byte, error){
		"openPassFile":  func(p string, n int64) ([]byte, error) { return openPassFile("test file", p, n) },
		"readAdminFile": func(p string, n int64) ([]byte, error) { return readAdminFile(p, "test file", n, false) },
	}
	for name, read := range readers {
		ok := write(name+"-ok", secret, 0o600)
		if b, err := read(ok, 64); err != nil || string(b) != secret {
			t.Errorf("%s: a private file: %q, %v", name, b, err)
		}
		if b, err := read(write(name+"-ro", secret, 0o400), 64); err != nil || string(b) != secret {
			t.Errorf("%s: a read-only private file: %q, %v", name, b, err)
		}
		if _, err := read(write(name+"-edge", strings.Repeat("a", 64), 0o600), 64); err != nil {
			t.Errorf("%s: a file of exactly the limit: %v", name, err)
		}
		refused := map[string]string{
			"one byte over the limit": write(name+"-big", strings.Repeat("a", 65), 0o600),
			"group readable":          write(name+"-g", secret, 0o640),
			"group writable":          write(name+"-gw", secret, 0o620),
			"world readable":          write(name+"-o", secret, 0o604),
			"world and group":         write(name+"-og", secret, 0o644),
			"missing":                 filepath.Join(dir, name+"-missing"),
			"a directory":             dir,
		}
		if os.Getuid() != 0 {
			refused["unreadable"] = write(name+"-0", secret, 0)
		}
		link := filepath.Join(dir, name+"-link")
		os.Symlink(refused["missing"], link)
		refused["a dangling link"] = link
		for what, path := range refused {
			b, err := read(path, 64)
			if err == nil {
				t.Errorf("%s: %s: accepted", name, what)
				continue
			}
			if len(b) != 0 || strings.Contains(err.Error(), secret) {
				t.Errorf("%s: %s: returned or printed content: %q %v", name, what, b, err)
			}
			if !strings.Contains(err.Error(), "test file") {
				t.Errorf("%s: %s: the error does not name the file: %v", name, what, err)
			}
		}
		// a link to a private file is followed
		good := filepath.Join(dir, name+"-goodlink")
		if err := os.Symlink(ok, good); err != nil {
			t.Fatal(err)
		}
		if b, err := read(good, 64); err != nil || string(b) != secret {
			t.Errorf("%s: a link to a private file: %q, %v", name, b, err)
		}
	}
	// the admin file may demand exactly 0600
	if _, err := readAdminFile(write("admin-ro", secret, 0o400), "admin token file", 64, true); err == nil || !strings.Contains(err.Error(), "needs mode 0600") {
		t.Errorf("exact mode with 0400: %v", err)
	}
	if _, err := readAdminFile(write("admin-rw", secret, 0o600), "admin token file", 64, true); err != nil {
		t.Errorf("exact mode with 0600: %v", err)
	}
}

func TestKidAndRemoteIPChecks(t *testing.T) {
	for _, k := range []string{"a", "key-1", "K.2_x", strings.Repeat("k", 32)} {
		if !validKid(k) {
			t.Errorf("kid %q refused", k)
		}
	}
	for _, k := range []string{"", strings.Repeat("k", 33), "a b", "a/b", "a:b", "ä", "a\n", "a=", "a,b"} {
		if validKid(k) {
			t.Errorf("kid %q accepted", k)
		}
	}
	// remoteIP reads the socket's address only: a header cannot change it, and an address without a port is "unknown"
	r := &http.Request{RemoteAddr: "192.0.2.7:5555", Header: http.Header{"X-Forwarded-For": {"198.51.100.1"}, "X-Real-Ip": {"198.51.100.2"}, "Forwarded": {"for=198.51.100.3"}}}
	if got := remoteIP(r); got != "192.0.2.7" {
		t.Errorf("remoteIP = %q", got)
	}
	r.RemoteAddr = "[2001:db8::1]:80"
	if got := remoteIP(r); got != "2001:db8::1" {
		t.Errorf("remoteIP of IPv6 = %q", got)
	}
	for _, bad := range []string{"", "192.0.2.7", "@"} {
		r.RemoteAddr = bad
		if got := remoteIP(r); got != "unknown" {
			t.Errorf("remoteIP(%q) = %q, want unknown", bad, got)
		}
	}
}
