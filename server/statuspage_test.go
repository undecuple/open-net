package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"
)

// TestStatusPageDefaultOff: the -http flag has no default address, so the
// status page and /api/stats are off unless asked for.
func TestStatusPageDefaultOff(t *testing.T) {
	t.Setenv("OPEN_NET_HTTP", "")
	os.Unsetenv("OPEN_NET_HTTP")
	os.Unsetenv("PSNR_HTTP")
	if got := envStr("http", ""); got != "" {
		t.Fatalf("http with no variable set gave %q", got)
	}
	usage := runUsage(t)
	if !strings.Contains(usage, "off unless set") {
		t.Errorf("usage of -http does not say it is off by default:\n%s", usage)
	}
}

func runUsage(t *testing.T) string {
	t.Helper()
	if testing.Short() {
		t.Skip("starts the server in a subprocess")
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestMainProcess$")
	cmd.Env = append(cleanEnv(), "OPEN_NET_TEST_MAIN=1", "OPEN_NET_TEST_ARGS=-h")
	out, _ := cmd.CombinedOutput()
	return string(out)
}

func cleanEnv() []string {
	var env []string
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "OPEN_NET_") && !strings.HasPrefix(e, "RE_PSN_") && !strings.HasPrefix(e, "PSNR_") {
			env = append(env, e)
		}
	}
	return env
}

// startMain runs the real main in a subprocess with the given extra
// environment and arguments, waits for its "started" line, and returns the
// process and every log line read until then.
func startMain(t *testing.T, env []string, args ...string) (*exec.Cmd, string) {
	t.Helper()
	if testing.Short() {
		t.Skip("starts the server in a subprocess")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestMainProcess$")
	cmd.Env = append(cleanEnv(), "OPEN_NET_TEST_MAIN=1", "OPEN_NET_ADDR=127.0.0.1:0", "OPEN_NET_LOG_LEVEL=info")
	cmd.Env = append(cmd.Env, "OPEN_NET_TEST_ARGS="+strings.Join(args, "\x1f"))
	cmd.Env = append(cmd.Env, env...)
	pr, pw := io.Pipe()
	cmd.Stdout, cmd.Stderr = pw, pw
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait(); pw.Close() })
	lines := make(chan string)
	go func() {
		sc := bufio.NewScanner(pr)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	var log strings.Builder
	deadline := time.After(20 * time.Second)
	started := false
	var settle <-chan time.Time
	for {
		select {
		case l, ok := <-lines:
			if !ok {
				t.Fatalf("server stopped:\n%s", log.String())
			}
			log.WriteString(l + "\n")
			if !started && strings.Contains(l, "msg=started") {
				// The status page line, if any, follows "started" at once.
				started, settle = true, time.After(500*time.Millisecond)
			}
		case <-settle:
			go func() {
				for range lines {
				}
			}()
			return cmd, log.String()
		case <-deadline:
			t.Fatalf("server did not start:\n%s", log.String())
		}
	}
}

// listeningTCP counts the listening TCP sockets the process pid owns, from
// /proc (Linux only).
func listeningTCP(t *testing.T, pid int) int {
	t.Helper()
	fds, err := os.ReadDir(fmt.Sprintf("/proc/%d/fd", pid))
	if err != nil {
		t.Fatal(err)
	}
	inodes := map[string]bool{}
	for _, fd := range fds {
		link, err := os.Readlink(fmt.Sprintf("/proc/%d/fd/%s", pid, fd.Name()))
		if err == nil && strings.HasPrefix(link, "socket:[") {
			inodes[strings.TrimSuffix(strings.TrimPrefix(link, "socket:["), "]")] = true
		}
	}
	n := 0
	for _, f := range []string{"tcp", "tcp6"} {
		b, err := os.ReadFile(fmt.Sprintf("/proc/%d/net/%s", pid, f))
		if err != nil {
			continue
		}
		for _, row := range strings.Split(string(b), "\n")[1:] {
			c := strings.Fields(row)
			if len(c) > 9 && c[3] == "0A" && inodes[c[9]] {
				n++
			}
		}
	}
	return n
}

// statusAddr returns the address the status page is listening on, from the
// server's "status page" log line. Tests start the page on 127.0.0.1:0 and
// read the port back, so no other process can take the port between a probe
// and the server's bind.
func statusAddr(t *testing.T, log string) string {
	t.Helper()
	m := statusAddrRE.FindStringSubmatch(log)
	if m == nil {
		t.Fatalf("no status page address in the log:\n%s", log)
	}
	if _, port, err := net.SplitHostPort(m[1]); err != nil || port == "0" {
		t.Fatalf("the status page line names %q, not the port the page listens on:\n%s", m[1], log)
	}
	return m[1]
}

var statusAddrRE = regexp.MustCompile(`msg="status page" addr=(\S+)`)

// TestStatusPageTakenPort: when another process holds the -http port, the
// server stops with the bind error, as before, and logs no status page line.
func TestStatusPageTakenPort(t *testing.T) {
	if testing.Short() {
		t.Skip("starts the server in a subprocess")
	}
	held, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestMainProcess$")
	cmd.Env = append(cleanEnv(), "OPEN_NET_TEST_MAIN=1", "OPEN_NET_ADDR=127.0.0.1:0", "OPEN_NET_LOG_LEVEL=info",
		"OPEN_NET_TEST_ARGS=-http\x1f"+held.Addr().String())
	out, err := cmd.CombinedOutput()
	if err == nil || ctx.Err() != nil {
		t.Fatalf("the server did not stop on a taken status port (err %v):\n%s", err, out)
	}
	if !strings.Contains(string(out), "address already in use") && !strings.Contains(string(out), "bind") {
		t.Errorf("no bind error in the output:\n%s", out)
	}
	if strings.Contains(string(out), `msg="status page"`) {
		t.Errorf("a status page line for a page that never listened:\n%s", out)
	}
}

// TestStatusPageBoundAddr: -http with port 0 opens the page on a port the
// system picks, and the status page line names that port, not port 0.
func TestStatusPageBoundAddr(t *testing.T) {
	_, log := startMain(t, nil, "-http", "127.0.0.1:0")
	addr := statusAddr(t, log)
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Get("http://" + addr + "/api/stats")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("/api/stats at the logged address %s: %s", addr, resp.Status)
	}
}

// TestStatusPageOff: with no -http the server logs no status page line,
// opens no listener besides the game's, and the old default address does not
// answer /api/stats.
func TestStatusPageOff(t *testing.T) {
	old := "127.0.0.1:36101"
	oldFree := false
	if ln, err := net.Listen("tcp", old); err == nil {
		ln.Close()
		oldFree = true
	}
	cmd, log := startMain(t, nil)
	if strings.Contains(log, "status page") {
		t.Errorf("status page logged with -http unset:\n%s", log)
	}
	if runtime.GOOS == "linux" {
		if n := listeningTCP(t, cmd.Process.Pid); n != 1 {
			t.Errorf("%d listening TCP sockets, want only the game's", n)
		}
	}
	if oldFree {
		c := http.Client{Timeout: 2 * time.Second}
		if resp, err := c.Get("http://" + old + "/api/stats"); err == nil {
			resp.Body.Close()
			t.Errorf("/api/stats answered on %s with -http unset: %s", old, resp.Status)
		}
	}
}

// TestStatusPageOn: -http (or OPEN_NET_HTTP) turns the page and /api/stats on
// at that address, as before, and -http-token still guards them.
func TestStatusPageOn(t *testing.T) {
	for _, c := range []struct {
		name        string
		env         func(addr string) []string
		args        func(addr string) []string
		token       string
		publicRooms bool
	}{
		{"flag", nil, func(a string) []string { return []string{"-http", a} }, "", false},
		{"variable", func(a string) []string { return []string{"OPEN_NET_HTTP=" + a} }, nil, "", false},
		{"token", nil, func(a string) []string { return []string{"-http", a, "-http-token", "s3cret-test"} }, "s3cret-test", false},
		{"public rooms flag", nil, func(a string) []string {
			return []string{"-http", a, "-http-token", "s3cret-test", "-public-rooms"}
		}, "s3cret-test", true},
		{"public rooms variable", func(a string) []string {
			return []string{"OPEN_NET_HTTP=" + a, "OPEN_NET_HTTP_TOKEN=s3cret-test", "OPEN_NET_PUBLIC_ROOMS=true"}
		}, nil, "s3cret-test", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			var env, args []string
			if c.env != nil {
				env = c.env("127.0.0.1:0")
			}
			if c.args != nil {
				args = c.args("127.0.0.1:0")
			}
			cmd, log := startMain(t, env, args...)
			addr := statusAddr(t, log)
			if !strings.Contains(log, `msg="status page"`) {
				t.Errorf("no status page line:\n%s", log)
			}
			if runtime.GOOS == "linux" {
				if n := listeningTCP(t, cmd.Process.Pid); n != 2 {
					t.Errorf("%d listening TCP sockets, want the game's and the status page's", n)
				}
			}
			cl := http.Client{Timeout: 5 * time.Second}
			url := "http://" + addr + "/api/stats"
			if c.token != "" {
				resp, err := cl.Get(url)
				if err != nil {
					t.Fatal(err)
				}
				resp.Body.Close()
				if resp.StatusCode != http.StatusUnauthorized {
					t.Errorf("no token: %s, want 401", resp.Status)
				}
				// RFC 9110 section 15.5.2: a 401 carries a challenge, as the admin API's do.
				if got := resp.Header.Get("WWW-Authenticate"); got != "Bearer" {
					t.Errorf("no token: WWW-Authenticate %q, want Bearer", got)
				}
				url += "?token=" + c.token
			}
			resp, err := cl.Get(url)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			var v map[string]any
			if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&v) != nil {
				t.Fatalf("/api/stats: %s", resp.Status)
			}
			roomsURL := "http://" + addr + "/api/rooms"
			want := http.StatusNotFound
			if c.publicRooms {
				want = http.StatusOK
			} else if c.token != "" {
				roomsURL += "?token=" + c.token
			}
			rooms, err := cl.Get(roomsURL)
			if err != nil {
				t.Fatal(err)
			}
			rooms.Body.Close()
			if rooms.StatusCode != want {
				t.Errorf("/api/rooms: got %s, want %d", rooms.Status, want)
			}
		})
	}
}

func TestPublicRoomsRequiresStatusListener(t *testing.T) {
	if testing.Short() {
		t.Skip("starts the server in a subprocess")
	}
	for _, c := range []struct {
		name string
		args string
		env  []string
	}{
		{"flag", "-public-rooms", nil},
		{"variable", "", []string{"OPEN_NET_PUBLIC_ROOMS=true"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestMainProcess$")
			cmd.Env = append(cleanEnv(), "OPEN_NET_TEST_MAIN=1", "OPEN_NET_TEST_ARGS="+c.args, "OPEN_NET_ADDR=127.0.0.1:0")
			cmd.Env = append(cmd.Env, c.env...)
			out, err := cmd.CombinedOutput()
			exit, ok := err.(*exec.ExitError)
			if !ok || exit.ExitCode() != 1 || !strings.Contains(string(out), "-public-rooms needs -http") ||
				strings.Contains(string(out), "msg=started") {
				t.Fatalf("want startup refusal with exit 1, got %v:\n%s", err, out)
			}
		})
	}
}

func TestStatusRequiresTokenBeforeStartup(t *testing.T) {
	for _, c := range []struct {
		name, args string
		env        []string
	}{
		{"flag", "-http=:0", nil},
		{"environment", "", []string{"OPEN_NET_HTTP=[::]:0"}},
		{"public feed", "-public-rooms", []string{"OPEN_NET_HTTP=0.0.0.0:0"}},
		{"empty override", "-http-token=", []string{"OPEN_NET_HTTP=:0", "OPEN_NET_HTTP_TOKEN=hidden-test-value"}},
		{"blank", "-http=:0", []string{"OPEN_NET_HTTP_TOKEN=  "}},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestMainProcess$")
			cmd.Env = append(cleanEnv(), "OPEN_NET_TEST_MAIN=1", "OPEN_NET_TEST_ARGS="+c.args, "OPEN_NET_ADDR=127.0.0.1:0")
			cmd.Env = append(cmd.Env, c.env...)
			out, err := cmd.CombinedOutput()
			exit, ok := err.(*exec.ExitError)
			if !ok || exit.ExitCode() != 1 || !strings.Contains(string(out), "-http-token") || strings.Contains(string(out), "msg=started") || strings.Contains(string(out), "hidden-test-value") {
				t.Errorf("expected a redacted startup refusal, got %v", err)
			}
		})
	}
}
