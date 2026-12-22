package main

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// TestHTTPAddrFileNamesBoundListener runs the real main with -http
// 127.0.0.1:0 and -http-addr-file, and checks that the file names the port
// the status listener holds (a request to it is answered by this server at
// once, and with 200 once its game ports are ready), is mode 0600, is never
// seen half written, and is removed at stop.
func TestHTTPAddrFileNamesBoundListener(t *testing.T) {
	if testing.Short() {
		t.Skip("starts the server in a subprocess")
	}
	for _, c := range []struct {
		name string
		env  func(path string) []string
		args func(path string) string
	}{
		{"flag", func(string) []string { return nil }, func(p string) string { return "-http-addr-file\x1f" + p }},
		{"variable", func(p string) []string { return []string{"OPEN_NET_HTTP_ADDR_FILE=" + p} }, func(string) string { return "" }},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := privateTempDir(t)
			path := filepath.Join(dir, "addr")
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestMainProcess$")
			cmd.Env = append(cleanEnv(), "OPEN_NET_TEST_MAIN=1", "OPEN_NET_ADDR=127.0.0.1:0", "OPEN_NET_HTTP=127.0.0.1:0",
				"OPEN_NET_HTTP_TOKEN=synthetic-status-token", "OPEN_NET_TEST_ARGS="+c.args(path))
			cmd.Env = append(cmd.Env, c.env(path)...)
			var out bytes.Buffer
			var outMu sync.Mutex
			cmd.Stdout = lockedWriter{&outMu, &out}
			cmd.Stderr = cmd.Stdout
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() { done <- cmd.Wait() }()
			defer func() {
				cmd.Process.Kill()
				<-done
			}()
			// Poll as fast as possible from the moment the process starts: every read that finds the file must find it
			// whole.
			var got []byte
			deadline := time.Now().Add(20 * time.Second)
			for {
				b, err := os.ReadFile(path)
				if err == nil {
					if len(b) == 0 || b[len(b)-1] != '\n' {
						t.Fatalf("read a partial address file: %q", b)
					}
					got = b
					break
				}
				if !errors.Is(err, os.ErrNotExist) && !addrFileNotYet(err) {
					t.Fatal(err)
				}
				select {
				case err := <-done:
					done <- err // the deferred cleanup waits for it too
					outMu.Lock()
					defer outMu.Unlock()
					t.Fatalf("server stopped before writing the file: %v\n%s", err, out.String())
				default:
				}
				if time.Now().After(deadline) {
					t.Fatal("no address file")
				}
			}
			addr := strings.TrimSuffix(string(got), "\n")
			host, port, err := net.SplitHostPort(addr)
			n, perr := strconv.Atoi(port)
			if err != nil || perr != nil || host != "127.0.0.1" || n < 1 || n > 65535 {
				t.Fatalf("address file holds %q, want 127.0.0.1 and a bound port", got)
			}
			if runtime.GOOS != "windows" {
				st, err := os.Stat(path)
				if err != nil || st.Mode().Perm() != 0o600 {
					t.Fatalf("address file mode: %v %v", st.Mode(), err)
				}
			}
			// The port in the file is this server's status listener, answering already: the file was written after the bind, so
			// every request must be answered. The game ports open after that, so /healthz may say 503 for a moment.
			client := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{Proxy: nil}}
			ready := time.Now().Add(5 * time.Second)
			for {
				req, err := http.NewRequest(http.MethodGet, "http://"+addr+"/healthz", nil)
				if err != nil {
					t.Fatal(err)
				}
				req.Header.Set("Authorization", "Bearer synthetic-status-token")
				res, err := client.Do(req)
				if err != nil {
					t.Fatalf("status listener not at the address in the file: %v", err)
				}
				res.Body.Close()
				if res.StatusCode == http.StatusOK {
					break
				}
				if res.StatusCode != http.StatusServiceUnavailable {
					t.Fatalf("/healthz at the file's address: %d", res.StatusCode)
				}
				if time.Now().After(ready) {
					t.Fatal("/healthz at the file's address still answers 503 after 5 s")
				}
				time.Sleep(20 * time.Millisecond)
			}
			entries, _ := os.ReadDir(dir)
			if len(entries) != 1 {
				t.Fatalf("the folder holds %d entries, want only the address file (no temporary file left)", len(entries))
			}
			if runtime.GOOS == "windows" {
				return // no SIGTERM to stop it cleanly
			}
			if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
				t.Fatal(err)
			}
			select {
			case <-done:
				done <- nil
			case <-time.After(10 * time.Second):
				t.Fatal("server did not stop")
			}
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("address file survived the stop: %v", err)
			}
		})
	}
}

type lockedWriter struct {
	mu *sync.Mutex
	b  *bytes.Buffer
}

func (w lockedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.Write(p)
}

// privateTempDir is a t.TempDir with mode 0700 (TempDir's mode depends on the umask).
func privateTempDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

// TestHTTPAddrFileRefusals: a folder that group or others can write, a
// missing folder, and the setting without -http stop the server at start,
// with an error that names the setting and not the path.
func TestHTTPAddrFileRefusals(t *testing.T) {
	if testing.Short() {
		t.Skip("starts the server in a subprocess")
	}
	open := t.TempDir()
	if err := os.Chmod(open, 0o777); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, http, path, want string
	}{
		{"no -http", "", filepath.Join(privateTempDir(t), "addr"), "-http-addr-file needs -http"},
		{"missing folder", "127.0.0.1:0", filepath.Join(privateTempDir(t), "missing", "addr"), "-http-addr-file: its folder cannot be used"},
	}
	if runtime.GOOS != "windows" {
		cases = append(cases, struct{ name, http, path, want string }{"open folder", "127.0.0.1:0", filepath.Join(open, "addr"),
			"-http-addr-file: its folder can be written by group or others"})
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestMainProcess$")
			cmd.Env = append(cleanEnv(), "OPEN_NET_TEST_MAIN=1", "OPEN_NET_ADDR=127.0.0.1:0", "OPEN_NET_HTTP="+c.http,
				"OPEN_NET_TEST_ARGS=-http-addr-file\x1f"+c.path)
			out, err := cmd.CombinedOutput()
			exit, ok := err.(*exec.ExitError)
			if !ok || exit.ExitCode() != 1 || !strings.Contains(string(out), c.want) || strings.Contains(string(out), "msg=started") {
				t.Fatalf("want a refusal at start with %q, got %v:\n%s", c.want, err, out)
			}
			if strings.Contains(string(out), c.path) || strings.Contains(string(out), filepath.Dir(c.path)) {
				t.Fatalf("the error shows the path:\n%s", out)
			}
			if _, err := os.Stat(c.path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("a refused start wrote the file: %v", err)
			}
		})
	}
}

// TestCheckAddrFileDirModes: a folder only the owner can write passes, one
// that group or others can write is refused (the mode check is skipped on
// Windows).
func TestCheckAddrFileDirModes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no mode bits on Windows")
	}
	for _, c := range []struct {
		mode os.FileMode
		ok   bool
	}{{0o700, true}, {0o755, true}, {0o500, true}, {0o720, false}, {0o702, false}, {0o770, false}, {0o777, false}, {0o1777, false}} {
		dir := t.TempDir()
		if err := os.Chmod(dir, c.mode); err != nil {
			t.Fatal(err)
		}
		err := checkAddrFileDir("-http-addr-file", filepath.Join(dir, "addr"))
		if (err == nil) != c.ok {
			t.Errorf("mode %v: got %v, want ok=%v", c.mode, err, c.ok)
		}
		os.Chmod(dir, 0o700)
	}
	f := filepath.Join(privateTempDir(t), "file")
	if err := os.WriteFile(f, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := checkAddrFileDir("-http-addr-file", filepath.Join(f, "addr")); err == nil {
		t.Error("a file as the folder was accepted")
	}
}

// TestWriteAddrFileWholeOrNothing rewrites the file many times while another
// goroutine reads it: every read finds no file or a whole address, never an
// empty or cut one, the mode is 0600 and no temporary file is left behind.
func TestWriteAddrFileWholeOrNothing(t *testing.T) {
	dir := privateTempDir(t)
	path := filepath.Join(dir, "addr")
	addrs := []string{"127.0.0.1:1", "127.0.0.1:65535", "[::1]:36101"}
	var stop atomic.Bool
	bad := make(chan string, 1)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for !stop.Load() {
			b, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			ok := false
			for _, a := range addrs {
				ok = ok || string(b) == a+"\n"
			}
			if !ok {
				select {
				case bad <- string(b):
				default:
				}
				return
			}
		}
	}()
	for i := 0; i < 500; i++ {
		if runtime.GOOS == "windows" && i%2 == 1 {
			os.Remove(path) // Windows: a rename over a file another handle has open can fail; the test is about readers
		}
		if err := writeAddrFile("-http-addr-file", path, addrs[i%len(addrs)]); err != nil && runtime.GOOS != "windows" {
			t.Fatal(err)
		}
	}
	stop.Store(true)
	wg.Wait()
	select {
	case b := <-bad:
		t.Fatalf("a reader saw %q", b)
	default:
	}
	if runtime.GOOS != "windows" {
		if st, err := os.Stat(path); err != nil || st.Mode().Perm() != 0o600 {
			t.Fatalf("mode %v, err %v", st.Mode(), err)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("%d entries left in the folder, want 1 (%v)", len(entries), err)
	}
	// Removal at stop leaves a file that no longer holds this server's address.
	if err := os.WriteFile(path, []byte("127.0.0.1:2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	removeAddrFile(path, "127.0.0.1:1")
	if _, err := os.Stat(path); err != nil {
		t.Fatal("removed a file holding another address")
	}
	removeAddrFile(path, "127.0.0.1:2")
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("did not remove its own file")
	}
}
