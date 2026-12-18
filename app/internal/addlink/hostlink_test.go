package addlink

// The server binary's `open-net host` and `open-net init` print open-net://add links and take a public address. They live in
// another module and cannot import this package, so this test builds the server and checks what they print with this
// package's own parser, and that the address rules of the two agree on one table. Skipped without a Go toolchain or the
// server source (a copy of the app on its own).

import (
	"bufio"
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// buildServer builds ./server of the repository into dir and returns the binary, or skips the test.
func buildServer(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Skip(err)
	}
	if _, err := os.Stat(filepath.Join(root, "server", "main.go")); err != nil {
		t.Skip("no server source at " + filepath.Join(root, "server"))
	}
	gobin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("no go command on PATH")
	}
	bin := filepath.Join(t.TempDir(), "open-net")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	cmd := exec.Command(gobin, "build", "-o", bin, "./server")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build ./server: %v\n%s", err, out)
	}
	return bin
}

// cleanEnv drops OPEN_NET_ and PSNR_ settings: host mode refuses to start with them set.
func cleanEnv() []string {
	var env []string
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "OPEN_NET_") && !strings.HasPrefix(e, "PSNR_") && !strings.HasPrefix(e, "RE_PSN_") {
			env = append(env, e)
		}
	}
	return env
}

// hostLink starts `open-net host` with args, reads the join link it prints and stops it. The only process killed is the one
// this function started.
func hostLink(t *testing.T, bin string, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, append([]string{"host", "-port", "0", "-listen", "127.0.0.1"}, args...)...)
	cmd.Env = cleanEnv()
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	cmd.Stderr = &log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		stdin.Close()
		cmd.Process.Kill()
		cmd.Wait()
	}()
	sc := bufio.NewScanner(stdout)
	for sc.Scan() {
		if link, ok := strings.CutPrefix(sc.Text(), "Join link: "); ok {
			return link
		}
	}
	t.Fatalf("no join link printed: %v\n%s", sc.Err(), log.String())
	return ""
}

func TestHostPrintsALinkTheAppParses(t *testing.T) {
	bin := buildServer(t)
	for _, c := range []struct{ public, name, host string }{
		{"play.example.org", "", "play.example.org"},
		{"Play.Example.ORG.", "Friday crew", "play.example.org"},
		{"203.0.113.7", "", "203.0.113.7"},
		{"2001:db8::1", "", "2001:db8::1"},
		{"[2001:db8::1]", "", "2001:db8::1"},
		{"play.example.org", "Frída & co = ?", "play.example.org"},
	} {
		args := []string{"-public", c.public}
		if c.name != "" {
			args = append(args, "-name", c.name)
		}
		link := hostLink(t, bin, args...)
		offer, err := Parse(link)
		if err != nil {
			t.Fatalf("%v: the app refuses the printed link %q: %v", c, link, err)
		}
		if err := Check(offer); err != nil {
			t.Errorf("%v: %q is not in normal form: %v", c, link, err)
		}
		if offer.Link() != link {
			t.Errorf("%v: printed %q, the app writes the same offer as %q", c, link, offer.Link())
		}
		host, _, ok := splitHostPort(offer.Server)
		if !ok || host != c.host || offer.Name != c.name {
			t.Errorf("%v: the app reads server %q name %q", c, offer.Server, offer.Name)
		}
		if strings.Contains(link, "v1.") || strings.Count(link, "=") != strings.Count(link, "&")+1 {
			t.Errorf("%v: %q has a field beyond server, port and name", c, link)
		}
	}
}

func splitHostPort(s string) (host, port string, ok bool) {
	if strings.HasPrefix(s, "[") {
		end := strings.Index(s, "]:")
		if end < 0 {
			return "", "", false
		}
		return s[1:end], s[end+2:], true
	}
	h, p, found := strings.Cut(s, ":")
	return h, p, found
}

// TestInitAndHostAgreeWithTheAppOnAddresses: one table of public addresses; `open-net init` accepts one exactly when this
// package's Host does, and the link it prints parses to the host Host returns.
func TestInitAndHostAgreeWithTheAppOnAddresses(t *testing.T) {
	bin := buildServer(t)
	for _, in := range []string{
		"play.example.org", "PLAY.Example.ORG.", "203.0.113.7", "2001:db8::1", "[2001:db8::1]", "localhost", "a-b.c1.io", "xn--bcher-kva.example",
		"", " ", "a b", "-a.example.org", "a-.example.org", "a..b", ".", "127.1", "2130706433", "0x7f000001", "010.0.0.1",
		"example.org/path", "example.org:80", "user@example.org", "ex_ample.org", "exämple.org", "[example.org]", "[1.2.3.4]",
		"fe80::1%eth0", "1.2.3.4.5", "example.123", "0x7f.example.org", "010.example.org", strings.Repeat(strings.Repeat("a", 63)+".", 3) + strings.Repeat("a", 63), strings.Repeat("a", 64) + ".org", strings.Repeat("a.", 130) + "org",
	} {
		want, hostErr := Host(in)
		dir := t.TempDir()
		cmd := exec.Command(bin, "init", "-address", in, "-port", "36100", "-who", "open", "-data", "memory", "-format", "docker", "-out", dir)
		cmd.Env = cleanEnv()
		out, err := cmd.CombinedOutput()
		if (err == nil) != (hostErr == nil) {
			t.Errorf("%q: the app says %v, init says %v\n%s", in, hostErr, err, out)
			continue
		}
		if hostErr != nil {
			continue
		}
		var link string
		for _, l := range strings.Split(string(out), "\n") {
			if rest, ok := strings.CutPrefix(l, "Players add this server with: "); ok {
				link = rest
			}
		}
		offer, err := Parse(link)
		if err != nil {
			t.Errorf("%q: the app refuses init's link %q: %v", in, link, err)
			continue
		}
		if host, _, _ := splitHostPort(offer.Server); host != want {
			t.Errorf("%q: init's link names %q, the app's Host says %q", in, host, want)
		}
	}
}
