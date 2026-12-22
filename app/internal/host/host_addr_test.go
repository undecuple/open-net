package host

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// fakeChild stands in for the server when a Manager starts this test binary (HOSTTEST_FAKE_CHILD set; the Manager keeps
// variables that do not start with OPEN_NET_ or PSNR_). It checks that it was asked to bind its own status port and
// report it in the private folder, then:
//
//   - good: binds 127.0.0.1:0, writes the bound address to HOSTTEST_FAKE_BOUND and to -http-addr-file, and answers
//     /api/stats like the server (401 without the token the Manager passed in OPEN_NET_HTTP_TOKEN);
//   - write: binds 127.0.0.1:0 and writes HOSTTEST_FAKE_CONTENT, with {port} replaced by the bound port, to
//     -http-addr-file; any request that reaches it is appended to HOSTTEST_FAKE_HITS;
//   - silent: writes nothing;
//   - locked (Windows): writes an address, then holds the file open with no sharing, so the Manager cannot read it.
//
// Every mode then waits to be stopped.
func fakeChild(mode string, args []string) int {
	var httpAddr, addrFile string
	for i := 0; i+1 < len(args); i++ {
		switch args[i] {
		case "-http":
			httpAddr = args[i+1]
		case "-http-addr-file":
			addrFile = args[i+1]
		}
	}
	if httpAddr != "127.0.0.1:0" || addrFile == "" {
		fmt.Fprintln(os.Stderr, "fake child: not asked to bind its own status port and report it")
		return 3
	}
	if st, err := os.Stat(filepath.Dir(addrFile)); err != nil || (runtime.GOOS != "windows" && st.Mode().Perm() != 0o700) {
		fmt.Fprintln(os.Stderr, "fake child: the report folder is not private")
		return 4
	}
	write := func(path, content string) {
		if err := os.WriteFile(path+".tmp", []byte(content), 0o600); err != nil {
			os.Exit(5)
		}
		if err := os.Rename(path+".tmp", path); err != nil {
			os.Exit(5)
		}
	}
	token := os.Getenv("OPEN_NET_HTTP_TOKEN")
	switch mode {
	case "good", "write":
		ln, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			return 6
		}
		bound := ln.Addr().String()
		hits := os.Getenv("HOSTTEST_FAKE_HITS")
		go http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if hits != "" {
				if f, err := os.OpenFile(hits, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
					fmt.Fprintln(f, r.URL.Path, r.Header.Get("Authorization") != "")
					f.Close()
				}
			}
			if r.URL.Path != "/api/stats" || r.Header.Get("Authorization") != "Bearer "+token {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			fmt.Fprint(w, `{"version":"fake","clients":0,"relay":false}`)
		}))
		if mode == "good" {
			if p := os.Getenv("HOSTTEST_FAKE_BOUND"); p != "" {
				write(p, bound)
			}
			write(addrFile, bound+"\n")
		} else {
			_, port, _ := net.SplitHostPort(bound)
			write(addrFile, strings.ReplaceAll(os.Getenv("HOSTTEST_FAKE_CONTENT"), "{port}", port))
		}
	case "silent":
	case "locked":
		write(addrFile, "127.0.0.1:1\n")
		if !holdLocked(addrFile) {
			return 7
		}
	default:
		return 2
	}
	time.Sleep(time.Hour)
	return 0
}

func selfBinary(t *testing.T) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return self
}

// TestStartUsesReportedStatusAddress: Start asks the child to bind 127.0.0.1:0 and report the address, then talks to
// exactly the address the child reported.
func TestStartUsesReportedStatusAddress(t *testing.T) {
	bound := filepath.Join(t.TempDir(), "bound")
	t.Setenv("HOSTTEST_FAKE_CHILD", "good")
	t.Setenv("HOSTTEST_FAKE_BOUND", bound)
	m := New(selfBinary(t))
	defer m.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := m.Start(ctx, "127.0.0.1:1", false); err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(bound)
	if err != nil {
		t.Fatal(err)
	}
	origin, tokenFile := m.StatusSource()
	if origin != "http://"+string(want) || tokenFile == "" || !m.View().Running {
		t.Fatalf("status origin %q, want the reported http://%s", origin, want)
	}
	if err := m.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Dir(tokenFile)); !os.IsNotExist(err) {
		t.Fatal("private folder survived stop", err)
	}
}

// TestStartRefusesBadStatusAddress: a reported address that is not one loopback IP literal and a port from 1 to 65535 is
// refused at once, the child is stopped, and nothing (and so no token) is sent anywhere. 0.0.0.0 and the host name
// localhost would reach this computer's listener too, so they show that the refusal comes before any request.
func TestStartRefusesBadStatusAddress(t *testing.T) {
	for _, content := range []string{
		"0.0.0.0:{port}\n",
		"[::]:{port}\n",
		"localhost:{port}\n",
		"192.0.2.1:{port}\n",
		"127.0.0.1:0\n",
		"127.0.0.1:65536\n",
		"127.0.0.1:+{port}\n",
		"127.0.0.1:0{port}\n",
		"127.0.0.1\n",
		"127.0.0.1:{port}",
		"127.0.0.1:{port}\n127.0.0.1:{port}\n",
		"\n",
		"",
		strings.Repeat("1", 100) + "\n",
	} {
		t.Run(strconv.Quote(content), func(t *testing.T) {
			hits := filepath.Join(t.TempDir(), "hits")
			t.Setenv("HOSTTEST_FAKE_CHILD", "write")
			t.Setenv("HOSTTEST_FAKE_CONTENT", content)
			t.Setenv("HOSTTEST_FAKE_HITS", hits)
			m := New(selfBinary(t))
			defer m.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			began := time.Now()
			err := m.Start(ctx, "127.0.0.1:1", false)
			if err == nil || err.Error() != "server reported an unusable status address" {
				t.Fatalf("Start: %v, want the unusable status address refusal", err)
			}
			if time.Since(began) >= startTimeout {
				t.Fatal("the refusal waited for the start timeout")
			}
			m.mu.Lock()
			running := m.cmd != nil
			m.mu.Unlock()
			if running || m.View().Running {
				t.Fatal("the child was left running")
			}
			if a, b := m.StatusSource(); a != "" || b != "" {
				t.Fatal("refused address published as the status source")
			}
			if b, err := os.ReadFile(hits); err == nil {
				t.Fatalf("a request reached the child's listener after a refused address:\n%s", b)
			}
		})
	}
}

// TestStartTimesOutWithoutStatusAddress: a child that never reports its address is stopped when the start timeout ends.
func TestStartTimesOutWithoutStatusAddress(t *testing.T) {
	saved := startTimeout
	startTimeout = 500 * time.Millisecond
	defer func() { startTimeout = saved }()
	t.Setenv("HOSTTEST_FAKE_CHILD", "silent")
	m := New(selfBinary(t))
	defer m.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	began := time.Now()
	err := m.Start(ctx, "127.0.0.1:1", false)
	if err == nil || err.Error() != "server did not become ready" {
		t.Fatalf("Start: %v, want the readiness timeout", err)
	}
	if took := time.Since(began); took < startTimeout || took > startTimeout+5*time.Second {
		t.Fatalf("Start returned after %v, want about %v", took, startTimeout)
	}
	m.mu.Lock()
	running := m.cmd != nil
	m.mu.Unlock()
	if running || m.View().Running {
		t.Fatal("the silent child was left running")
	}
}

func TestParseStatusAddress(t *testing.T) {
	for in, want := range map[string]string{
		"127.0.0.1:1\n":     "127.0.0.1:1",
		"127.0.0.1:65535\n": "127.0.0.1:65535",
		"127.1.2.3:36101\n": "127.1.2.3:36101",
		"[::1]:36101\n":     "[::1]:36101",
	} {
		if got, err := parseStatusAddress(in); err != nil || got != want {
			t.Errorf("%q: %q %v, want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"198.51.100.7:80\n", "[::ffff:192.0.2.1]:80\n", "[fe80::1%lo]:80\n", "127.0.0.1:-1\n", "127.0.0.1: 80\n",
		" 127.0.0.1:80\n", "127.0.0.1:80\r\n", "127.0.0.1:80\n\n", "host:80\n"} {
		if got, err := parseStatusAddress(in); err == nil {
			t.Errorf("%q accepted as %q", in, got)
		}
	}
}
