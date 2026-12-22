package main

// Tests for `open-net host` and `open-net pass` (hostcmd.go): a friends-only server a client can reach and sign in to, a join
// link that carries the address and port only, secrets that stay out of the output, and refusals. The app module has a test
// that parses the printed link with the app's own parser (app/internal/addlink/hostlink_test.go).

import (
	"bytes"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// runningHost is an `open-net host` started in this process.
type runningHost struct {
	t       *testing.T
	stdin   *io.PipeWriter
	out     *syncBuf
	errOut  *syncBuf
	stop    chan os.Signal
	done    chan int
	link    string
	port    int
	stopped bool
}

func (h *runningHost) waitFor(sub string) string {
	h.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if s := h.out.String(); strings.Contains(s, sub) {
			return s
		}
		time.Sleep(10 * time.Millisecond)
	}
	h.t.Fatalf("no %q in the output after 5s:\n%s\nstderr:\n%s", sub, h.out.String(), h.errOut.String())
	return ""
}

// pass types "pass" and returns the pass the command prints.
func (h *runningHost) pass() string {
	h.t.Helper()
	before := strings.Count(h.out.String(), "Pass for friend")
	if _, err := io.WriteString(h.stdin, "pass\n"); err != nil {
		h.t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if m := regexp.MustCompile(`(?m)^(v1\.\S+)$`).FindAllString(h.out.String(), -1); len(m) > before {
			return m[len(m)-1]
		}
		time.Sleep(10 * time.Millisecond)
	}
	h.t.Fatalf("no pass printed:\n%s", h.out.String())
	return ""
}

func (h *runningHost) addr() string { return net.JoinHostPort("127.0.0.1", strconv.Itoa(h.port)) }

// shutdown stops the command as Ctrl-C does and returns its exit status.
func (h *runningHost) shutdown() int {
	h.t.Helper()
	h.stopped = true
	h.stop <- os.Interrupt
	select {
	case code := <-h.done:
		return code
	case <-time.After(10 * time.Second):
		h.t.Fatal("open-net host did not stop")
		return -1
	}
}

func startHostCmd(t *testing.T, args ...string) *runningHost {
	t.Helper()
	pr, pw := io.Pipe()
	h := &runningHost{t: t, stdin: pw, out: &syncBuf{}, errOut: &syncBuf{}, stop: make(chan os.Signal, 1), done: make(chan int, 1)}
	go func() { h.done <- runHostWith(args, nil, pr, h.out, h.errOut, h.stop) }()
	t.Cleanup(func() {
		pw.Close()
		if !h.stopped {
			select {
			case h.stop <- os.Interrupt:
			default:
			}
			select {
			case <-h.done:
			case <-time.After(10 * time.Second):
			}
		}
	})
	text := h.waitFor("Join link: ")
	h.link = strings.TrimSpace(strings.SplitN(strings.SplitN(text, "Join link: ", 2)[1], "\n", 2)[0])
	u, err := url.Parse(h.link)
	if err != nil {
		t.Fatalf("the link %q: %v", h.link, err)
	}
	if h.port, err = strconv.Atoi(u.Query().Get("port")); err != nil {
		t.Fatalf("the link %q has no port", h.link)
	}
	return h
}

// TestHostServesFriendsOnly: host starts a server a client can say HELLO to and sign in to with the pass it prints; a client
// without a pass, or with a pass from another key, gets no further.
func TestHostServesFriendsOnly(t *testing.T) {
	h := startHostCmd(t, "-port", "0", "-listen", "127.0.0.1", "-public", "play.example.org", "-name", "Friday crew")

	c := dialRaw(t, h.addr())
	if _, token, _ := helloAck(t, c, "guest"); token != 0 {
		t.Fatalf("HELLO registered a player without a pass: token %d", token)
	}
	if rt, r := c.call(msgCreateRoom, createRoomBody()); rt != msgError || r.u32() != errPass {
		t.Fatalf("a room before AUTH: 0x%02X, want ERROR %d", rt, errPass)
	}
	other, _ := newSigningKey(audienceFor("play.example.org", h.port))
	foreign, _ := other.mintPass(friendSub("7"), time.Now(), time.Hour)
	if rt, code := c.auth(foreign); rt != msgError || code != errPass {
		t.Fatalf("a pass from another key: 0x%02X %d", rt, code)
	}
	pass := h.pass()
	if rt, _ := c.auth(pass); rt != msgOK {
		t.Fatalf("the pass host printed: 0x%02X", rt)
	}
	if rt, _ := c.call(msgCreateRoom, createRoomBody()); rt != msgRoomJoined {
		t.Fatalf("a room after AUTH: 0x%02X", rt)
	}

	// The link has the address, the port and the label, and nothing else, and no part of any secret is anywhere in the output.
	u, err := url.Parse(h.link)
	if err != nil || u.Scheme != "open-net" || u.Host != "add" || u.Path != "" {
		t.Fatalf("link %q: %v", h.link, err)
	}
	q := u.Query()
	if len(q) != 3 || q.Get("server") != "play.example.org" || q.Get("port") != strconv.Itoa(h.port) || q.Get("name") != "Friday crew" {
		t.Fatalf("link query %v", q)
	}
	if strings.Contains(h.link, "v1.") || strings.Contains(h.link, pass[len("v1."):20]) {
		t.Fatalf("the link carries a pass: %q", h.link)
	}
	if code := h.shutdown(); code != 0 {
		t.Fatalf("exit %d:\n%s", code, h.errOut.String())
	}
	if strings.Contains(h.errOut.String(), "v1.") || strings.Contains(h.errOut.String(), pass) {
		t.Fatalf("a pass reached the log:\n%s", h.errOut.String())
	}
	if !strings.Contains(h.errOut.String(), "pass accepted") {
		t.Fatalf("no log line for the accepted pass:\n%s", h.errOut.String())
	}
}

// authAfterHello says HELLO and AUTH with a pass from k, for the audience k carries.
func (c *tc) authAfterHello(t *testing.T, k *signingKey) (byte, uint32) {
	helloAck(t, c, "other")
	pass, err := k.mintPass(friendSub("8"), time.Now(), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return c.auth(pass)
}

// TestHostMemoryOnlyLeavesNoFiles: with the default data setting nothing is written to the current folder or anywhere host can be
// told about: the signing key lives in the process only.
func TestHostMemoryOnlyLeavesNoFiles(t *testing.T) {
	dir := t.TempDir()
	cwd, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(cwd)
	h := startHostCmd(t, "-port", "0", "-listen", "127.0.0.1")
	h.pass()
	if code := h.shutdown(); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Fatalf("files left: %v", left)
	}
	if !strings.Contains(h.out.String(), "names this PC only") {
		t.Fatalf("no warning that the default link works on this PC only:\n%s", h.out.String())
	}
}

// TestHostDataFolderKeepsTheKey: a folder is made with mode 0700 and holds the signing key with mode 0600; a pass made from that
// file by `open-net pass` signs in to the running host, and after a restart on the same address the same file still works.
func TestHostDataFolderKeepsTheKey(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "host")
	port := strconv.Itoa(freeTCPPort(t))
	args := []string{"-port", port, "-listen", "127.0.0.1", "-public", "play.example.org", "-data", dir}
	key := filepath.Join(dir, signingName)
	for run := 1; run <= 2; run++ {
		h := startHostCmd(t, args...)
		if runtime.GOOS != "windows" {
			if fi, err := os.Stat(dir); err != nil || fi.Mode().Perm() != 0o700 {
				t.Fatalf("run %d: folder %v %v", run, fi, err)
			}
			if fi, err := os.Stat(key); err != nil || fi.Mode().Perm() != 0o600 {
				t.Fatalf("run %d: key file %v %v", run, fi, err)
			}
		}
		var out, errOut bytes.Buffer
		if code := runPassWith([]string{"-key", key, "-friend", "99"}, &out, &errOut); code != 0 {
			t.Fatalf("pass: %d %s", code, errOut.String())
		}
		c := dialRaw(t, h.addr())
		helloAck(t, c, "friend")
		if rt, _ := c.auth(strings.TrimSpace(out.String())); rt != msgOK {
			t.Fatalf("run %d: a pass from the key file: 0x%02X", run, rt)
		}
		// The same key signing for another address: only the audience check can refuse it.
		k, err := readSigningKey(key)
		if err != nil {
			t.Fatal(err)
		}
		elsewhere := *k
		elsewhere.audience = "elsewhere.example.org:" + port
		if rt, code := dialRaw(t, h.addr()).authAfterHello(t, &elsewhere); rt != msgError || code != errPass {
			t.Fatalf("run %d: the host's own key signing for another address: 0x%02X %d", run, rt, code)
		}
		if strings.Contains(h.out.String(), "Data    "+dir) == false {
			t.Fatalf("the data folder is not shown:\n%s", h.out.String())
		}
		if modeSaid := strings.Contains(h.out.String(), "mode 0700"); modeSaid != (runtime.GOOS != "windows") {
			t.Fatalf("on %s the banner says mode 0700: %v (Windows has no modes)\n%s", runtime.GOOS, modeSaid, h.out.String())
		}
		if code := h.shutdown(); code != 0 {
			t.Fatalf("run %d: exit %d:\n%s", run, code, h.errOut.String())
		}
	}
	// A different address with the same folder would make the old key's passes useless: refused, not silently replaced.
	code, _, errOut := runHostRefused(t, []string{"-port", strconv.Itoa(freeTCPPort(t)), "-listen", "127.0.0.1", "-public", "play.example.org", "-data", dir}, nil)
	if code != 1 || !strings.Contains(errOut, "another server address") {
		t.Fatalf("another port, same folder: exit %d: %q", code, errOut)
	}
}

// runHostRefused runs `open-net host` that should stop at once, and returns its status and outputs. A command that is still
// running after five seconds has started a server it should not have: it is stopped and the test fails.
func runHostRefused(t *testing.T, args, env []string) (int, string, string) {
	t.Helper()
	out, errOut := &syncBuf{}, &syncBuf{}
	stop := make(chan os.Signal, 1)
	done := make(chan int, 1)
	go func() { done <- runHostWith(args, env, strings.NewReader(""), out, errOut, stop) }()
	select {
	case code := <-done:
		return code, out.String(), errOut.String()
	case <-time.After(5 * time.Second):
		stop <- os.Interrupt
		<-done
		t.Fatalf("open-net host started although it should have been refused:\n%s", out.String())
		return 0, "", ""
	}
}

// TestHostRefusals: each planted bad setting stops host with a message that says what is wrong, before a server runs.
func TestHostRefusals(t *testing.T) {
	root := t.TempDir()
	wide := filepath.Join(root, "wide")
	if err := os.Mkdir(wide, 0o755); err != nil {
		t.Fatal(err)
	}
	os.Chmod(wide, 0o755)
	held, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	heldPort := strconv.Itoa(held.Addr().(*net.TCPAddr).Port)
	cases := []struct {
		name    string
		args    []string
		env     []string
		code    int
		want    string
		skipWin bool
	}{
		{"port negative", []string{"-port", "-1"}, nil, 2, "from 1 to 65535", false},
		{"port too big", []string{"-port", "70000"}, nil, 2, "from 1 to 65535", false},
		{"public empty", []string{"-public", ""}, nil, 2, "address is empty", false},
		{"public bad", []string{"-public", "my server"}, nil, 2, "host name or an IP address", false},
		{"public every interface", []string{"-public", "0.0.0.0"}, nil, 2, "every interface", false},
		{"public every interface v6", []string{"-public", "::"}, nil, 2, "every interface", false},
		{"listen with a port", []string{"-listen", "127.0.0.1:36100"}, nil, 2, "without a port", false},
		{"label too long", []string{"-name", strings.Repeat("x", 65)}, nil, 2, "longer than 64", false},
		{"data relative", []string{"-data", "scores"}, nil, 2, "full path", false},
		{"stray argument", []string{"now"}, nil, 2, "unexpected argument", false},
		{"production settings", nil, []string{"OPEN_NET_HTTP_TOKEN=hunter2"}, 2, "OPEN_NET_HTTP_TOKEN", false},
		{"port in use", []string{"-port", heldPort}, nil, 1, "address already in use", true},
		{"folder others can enter", []string{"-port", strconv.Itoa(freeTCPPort(t)), "-data", wide}, nil, 1, "chmod 700", true},
		{"port 0 with a data folder", []string{"-port", "0", "-data", filepath.Join(root, "p0")}, nil, 2, "-port 0 picks another port", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.skipWin && runtime.GOOS == "windows" {
				t.Skip()
			}
			code, out, errOut := runHostRefused(t, append([]string{"-listen", "127.0.0.1"}, c.args...), c.env)
			if code != c.code || !strings.Contains(errOut, c.want) {
				t.Fatalf("exit %d, stderr %q; want exit %d with %q", code, errOut, c.code, c.want)
			}
			if strings.Contains(errOut, "hunter2") || strings.Contains(out, "Join link") {
				t.Fatalf("a value leaked or a server started: %q %q", errOut, out)
			}
		})
	}
	t.Run("half a folder", func(t *testing.T) {
		dir := filepath.Join(root, "half")
		os.Mkdir(dir, 0o700)
		os.WriteFile(filepath.Join(dir, signingName), []byte("kid k1\n"), 0o600)
		code, out, errOut := runHostRefused(t, []string{"-port", strconv.Itoa(freeTCPPort(t)), "-listen", "127.0.0.1", "-data", dir}, nil)
		if code != 1 || !strings.Contains(errOut, "incomplete") || strings.Contains(out, "Join link") {
			t.Fatalf("a damaged key file: exit %d: %q", code, errOut)
		}
	})
	if runtime.GOOS != "windows" {
		t.Run("folder others can enter holding a key", func(t *testing.T) {
			dir := filepath.Join(root, "wide-with-key")
			os.Mkdir(dir, 0o755)
			os.Chmod(dir, 0o755)
			k, _ := newSigningKey("play.example.org:" + heldPort)
			os.WriteFile(filepath.Join(dir, signingName), []byte(k.encode()), 0o600)
			code, _, errOut := runHostRefused(t, []string{"-port", strconv.Itoa(freeTCPPort(t)), "-listen", "127.0.0.1", "-data", dir}, nil)
			if code != 1 || !strings.Contains(errOut, "chmod 700") {
				t.Fatalf("exit %d: %q", code, errOut)
			}
		})
		t.Run("key file others can read", func(t *testing.T) {
			dir := filepath.Join(root, "loose")
			os.Mkdir(dir, 0o700)
			k, _ := newSigningKey("play.example.org:" + heldPort)
			os.WriteFile(filepath.Join(dir, signingName), []byte(k.encode()), 0o644)
			os.Chmod(filepath.Join(dir, signingName), 0o644)
			code, _, errOut := runHostRefused(t, []string{"-port", strconv.Itoa(freeTCPPort(t)), "-listen", "127.0.0.1", "-data", dir}, nil)
			if code != 1 || !strings.Contains(errOut, "chmod 600") {
				t.Fatalf("exit %d: %q", code, errOut)
			}
		})
	}
}

// TestHostIgnoreEnvStarts: -ignore-env starts although settings are in the environment, and does not read them.
func TestHostIgnoreEnvStarts(t *testing.T) {
	pr, pw := io.Pipe()
	defer pw.Close()
	out, errOut := &syncBuf{}, &syncBuf{}
	stop := make(chan os.Signal, 1)
	done := make(chan int, 1)
	go func() {
		done <- runHostWith([]string{"-port", "0", "-listen", "127.0.0.1", "-ignore-env"}, []string{"OPEN_NET_ADDR=:1"}, pr, out, errOut, stop)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(out.String(), "Join link") {
		if time.Now().After(deadline) {
			t.Fatalf("did not start:\n%s", errOut.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	stop <- os.Interrupt
	if code := <-done; code != 0 {
		t.Fatalf("exit %d", code)
	}
}

// TestPassCommand: `open-net pass` prints the pass on stdout alone, names the friend on stderr without the pass, and refuses what
// it should.
func TestPassCommand(t *testing.T) {
	k, _ := newSigningKey("play.example.org:36100")
	key := filepath.Join(t.TempDir(), "key")
	os.WriteFile(key, []byte(k.encode()), 0o600)
	var out, errOut bytes.Buffer
	if code := runPassWith([]string{"-key", key, "-friend", "55", "-minutes", "10"}, &out, &errOut); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	pass := strings.TrimSpace(out.String())
	now := time.Now()
	cl, why, err := k.config().checkPass([]byte(pass), now)
	if err != nil || cl.sub != "github:55" || cl.exp > now.Add(10*time.Minute+2*time.Second).Unix() || cl.exp < now.Add(10*time.Minute-2*time.Second).Unix() {
		t.Fatalf("pass: %+v %s %v", cl, why, err)
	}
	if strings.Contains(errOut.String(), pass) || !strings.Contains(errOut.String(), "github:55") {
		t.Fatalf("stderr: %q", errOut.String())
	}
	// host has no revoked list: the advice says a pass cannot be cancelled there, and names the setting a server from init has.
	if e := errOut.String(); !strings.Contains(e, "open-net host cannot cancel") || !strings.Contains(e, "-pass-revoked-file") {
		t.Fatalf("the advice on refusing a friend is wrong for host: %q", e)
	}
	for name, c := range map[string]struct {
		args []string
		want string
	}{
		"no key":           {[]string{}, "usage"},
		"missing file":     {[]string{"-key", filepath.Join(filepath.Dir(key), "nope")}, "does not exist"},
		"minutes zero":     {[]string{"-key", key, "-minutes", "0"}, "-minutes must be from 1 to 60"},
		"minutes too big":  {[]string{"-key", key, "-minutes", "61"}, "-minutes must be from 1 to 60"},
		"friend zero lead": {[]string{"-key", key, "-friend", "007"}, "friend number"},
		"friend letters":   {[]string{"-key", key, "-friend", "bob"}, "friend number"},
		"stray":            {[]string{"-key", key, "extra"}, "usage"},
	} {
		var o, e bytes.Buffer
		if code := runPassWith(c.args, &o, &e); code == 0 || o.Len() != 0 || !strings.Contains(e.String(), c.want) {
			t.Errorf("%s: exit %d, stdout %q, stderr %q; want a refusal saying %q", name, code, o.String(), e.String(), c.want)
		}
	}
}

// TestHostLocalhostLinkIsWarned: -public localhost names this PC only, as 127.0.0.1 does, and gets the same warning.
func TestHostLocalhostLinkIsWarned(t *testing.T) {
	h := startHostCmd(t, "-port", "0", "-listen", "127.0.0.1", "-public", "localhost")
	if !strings.Contains(h.out.String(), "names this PC only") {
		t.Fatalf("no warning for -public localhost:\n%s", h.out.String())
	}
}

// TestHostListenTakesBrackets: -listen "[::1]", the way an IPv6 address is often written, listens on ::1.
func TestHostListenTakesBrackets(t *testing.T) {
	probe, err := net.Listen("tcp", "[::1]:0")
	if err != nil {
		t.Skip("no IPv6 loopback")
	}
	probe.Close()
	h := startHostCmd(t, "-port", "0", "-listen", "[::1]")
	c := dialRaw(t, net.JoinHostPort("::1", strconv.Itoa(h.port)))
	helloAck(t, c, "guest")
}
