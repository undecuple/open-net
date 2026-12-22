package main

// Tests for `open-net init` (initcmd.go) and the parts it shares with `open-net host` (hostkit.go). The main one feeds every
// combination of the answers to the real server (main, in a subprocess) and checks that it starts and does what the answers
// say. See docs/testing.md, "The init and host commands".

import (
	"bytes"
	"encoding/base64"
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// initRun runs `open-net init` with args and the given input and returns the status and both outputs.
func initRun(t *testing.T, stdin string, args ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := runInitWith(args, strings.NewReader(stdin), &out, &errOut)
	return code, out.String(), errOut.String()
}

// envLines reads a settings file as the server's environment: KEY=VALUE lines, # lines ignored.
func envLines(t *testing.T, body string) []string {
	t.Helper()
	var env []string
	for _, l := range strings.Split(body, "\n") {
		if l = strings.TrimSpace(l); l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		if !strings.HasPrefix(l, "OPEN_NET_") || !strings.Contains(l, "=") {
			t.Fatalf("not a setting line: %q", l)
		}
		env = append(env, l)
	}
	return env
}

func freeTCPPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func initReadFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestInitEveryAnswerCombinationIsAccepted: for each combination of who may join, where data is kept, snippet kind and kind of
// address, init writes files and the real server, started on that settings file, runs. Only what differs on a real
// machine is replaced: the data folder, the credentials folder or mount that holds the public key file, and the log format
// (text, which the test reads).
// Open servers let a player in with HELLO; friends-only servers keep a player out until AUTH, and take the pass init's own
// signing key makes.
func TestInitEveryAnswerCombinationIsAccepted(t *testing.T) {
	if testing.Short() {
		t.Skip("starts the server in a subprocess")
	}
	for _, who := range []string{whoOpen, whoFriends} {
		for _, data := range []string{dataMemory, dataDisk} {
			for _, format := range []string{formatSystemd, formatDocker} {
				for _, addr := range []string{"play.example.org", "203.0.113.7", "2001:db8::1"} {
					name := who + "/" + data + "/" + format + "/" + addr
					t.Run(name, func(t *testing.T) {
						out := filepath.Join(t.TempDir(), "out")
						port := freeTCPPort(t)
						code, stdout, stderr := initRun(t, "", "-address", addr, "-port", strconv.Itoa(port), "-who", who, "-data", data, "-format", format, "-out", out)
						if runtime.GOOS == "windows" && who == whoFriends && format == formatSystemd {
							// The unit names -out by a Unix path: init runs on the server, not on Windows.
							if code == 0 || !strings.Contains(stderr, "LoadCredential") {
								t.Fatalf("a friends-only systemd unit on Windows: exit %d: %s%s", code, stdout, stderr)
							}
							return
						}
						if code != 0 {
							t.Fatalf("exit %d: %s%s", code, stdout, stderr)
						}
						body := initReadFile(t, filepath.Join(out, envFileName))
						dataDir := t.TempDir()
						if !strings.Contains(body, "OPEN_NET_LOG_FORMAT=json\n") {
							t.Fatalf("the settings do not ask for JSON logs:\n%s", body)
						}
						// startMain reads the text log for its "started" line, so the log format is the one other change.
						body = strings.NewReplacer(systemdDefaultData, dataDir, dockerData, dataDir, "OPEN_NET_LOG_FORMAT=json", "OPEN_NET_LOG_FORMAT=text",
							systemdKeyPath, filepath.Join(out, keysFileName), dockerKeyPath, filepath.Join(out, keysFileName)).Replace(body)
						_, log := startMain(t, envLines(t, body))
						wantStore := "backend=memory"
						if data == dataDisk {
							wantStore = "backend=file"
						}
						if !strings.Contains(log, wantStore) {
							t.Fatalf("want %q in the log:\n%s", wantStore, log)
						}
						c := dialRaw(t, net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
						_, token, _ := helloAck(t, c, "init-test")
						if who == whoOpen {
							if token == 0 || strings.Contains(log, "sign-in passes") {
								t.Fatalf("open server: token %d, log:\n%s", token, log)
							}
							return
						}
						if token != 0 || !strings.Contains(log, "sign-in passes") {
							t.Fatalf("friends-only server let HELLO register a player: token %d, log:\n%s", token, log)
						}
						if rt, code := c.auth("v1.not.apass"); rt != msgError || code != errPass {
							t.Fatalf("a bad pass: 0x%02X %d, want ERROR %d", rt, code, errPass)
						}
						k, err := readSigningKey(filepath.Join(out, signingName))
						if err != nil {
							t.Fatal(err)
						}
						pass, err := k.mintPass(friendSub("1234"), time.Now(), time.Hour)
						if err != nil {
							t.Fatal(err)
						}
						if rt, _ := c.auth(pass); rt != msgOK {
							t.Fatalf("a pass made from the signing key init wrote: 0x%02X", rt)
						}
					})
				}
			}
		}
	}
}

// TestInitPrintsWhenNoOutFolder: without -out nothing is written, the settings and the snippet are shown, and the secrets are
// not part of what init makes in that case (a friends-only server needs -out).
func TestInitPrintsWhenNoOutFolder(t *testing.T) {
	dir := t.TempDir()
	cwd, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(cwd)
	code, out, errOut := initRun(t, "", "-address", "play.example.org", "-data", "disk", "-format", "docker")
	if code != 0 || errOut != "" {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	for _, want := range []string{"OPEN_NET_ADDR=:36100", "OPEN_NET_DB=file:/var/lib/open-net/scores.json", "open-net-data:/var/lib/open-net", `"36100:36100/udp"`} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Fatalf("files written without -out: %v", left)
	}
	if strings.Contains(out, "seed") {
		t.Fatalf("a key was printed:\n%s", out)
	}
}

// TestInitAsksWhatIsLeftOut: questions are asked for answers not given as flags, a bare Enter takes the default, and the
// answers make the same files as the flags.
func TestInitAsksWhatIsLeftOut(t *testing.T) {
	a, b := filepath.Join(t.TempDir(), "a"), filepath.Join(t.TempDir(), "b")
	code, out, errOut := initRun(t, "docker\nplay.example.org\n40000\nfriends\n/var/lib/open-net\n", "-out", a)
	if code != 0 {
		t.Fatalf("exit %d: %s%s", code, out, errOut)
	}
	for _, q := range []string{"1. Public host name", "2. Port", "3. Who may join", "4. Where scores are kept"} {
		if !strings.Contains(out, q) {
			t.Errorf("no question %q:\n%s", q, out)
		}
	}
	if code, _, e := initRun(t, "", "-address", "play.example.org", "-port", "40000", "-who", "friends", "-data", "/var/lib/open-net", "-format", "docker", "-out", b); code != 0 {
		t.Fatal(e)
	}
	for _, f := range []string{envFileName, composeName} {
		if initReadFile(t, filepath.Join(a, f)) != initReadFile(t, filepath.Join(b, f)) {
			t.Errorf("%s differs between prompts and flags", f)
		}
	}
	// the one answer with no default: no input is an error that says what to do
	code, _, errOut = initRun(t, "", "-out", filepath.Join(t.TempDir(), "x"))
	if code != 2 || !strings.Contains(errOut, "no answer to: 1. Public host name") || !strings.Contains(errOut, "flag") {
		t.Fatalf("no input: exit %d: %q", code, errOut)
	}
}

// TestInitRefusesBadAnswers: each planted bad answer stops init with a message that names the problem, and writes nothing.
func TestInitRefusesBadAnswers(t *testing.T) {
	good := []string{"-address", "play.example.org", "-who", "open", "-format", "systemd"}
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"port zero", []string{"-port", "0"}, "from 1 to 65535"},
		{"port too big", []string{"-port", "65536"}, "from 1 to 65535"},
		{"port negative", []string{"-port", "-5"}, "from 1 to 65535"},
		{"empty name", []string{"-address", ""}, "address is empty"},
		{"name with space", []string{"-address", "my server"}, "host name or an IP address"},
		{"name with dash first", []string{"-address", "-x.example.org"}, "host name or an IP address"},
		{"name that is a number", []string{"-address", "2130706433"}, "host name or an IP address"},
		{"name with a path", []string{"-address", "example.org/x"}, "host name or an IP address"},
		{"name with a port", []string{"-address", "example.org:36100"}, "host name or an IP address"},
		{"who", []string{"-who", "everyone"}, `"open" or "friends"`},
		{"format", []string{"-format", "k8s"}, `"systemd" or "docker"`},
		{"data relative", []string{"-data", "scores"}, "full path"},
		{"data dotdot", []string{"-data", "/var/lib/psnr/../x"}, "no .."},
		{"data space", []string{"-data", "/var/lib/my data"}, "character other than"},
		{"data newline", []string{"-data", "/var/lib/x\nOPEN_NET_RELAY=true"}, "character other than"},
		{"data root", []string{"-data", "/"}, "full path"},
		{"systemd data outside var lib", []string{"-data", "/srv/scores"}, "/var/lib/<name>"},
		{"systemd data below a state folder", []string{"-data", "/var/lib/foo/bar"}, "one folder directly under /var/lib"},
		{"systemd data in systemd's own folder", []string{"-data", "/var/lib/private"}, "systemd keeps"},
		{"docker data elsewhere", []string{"-format", "docker", "-data", "/data"}, "/var/lib/open-net"},
		{"friends without out", []string{"-who", "friends"}, "needs -out"},
		{"extra argument", []string{"stray"}, "unexpected argument"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out := filepath.Join(t.TempDir(), "out")
			args := append(append([]string{}, good...), c.args...)
			if c.name != "friends without out" {
				args = append(args, "-out", out)
			}
			code, stdout, stderr := initRun(t, "", args...)
			if code == 0 {
				t.Fatalf("accepted:\n%s", stdout)
			}
			if !strings.Contains(stderr, c.want) {
				t.Fatalf("message %q lacks %q", stderr, c.want)
			}
			if _, err := os.Stat(out); err == nil {
				t.Fatalf("%s was made although init refused", out)
			}
		})
	}
}

// TestInitDoesNotOverwrite: a file that is already there is kept without -force, and nothing else is written either; with
// -force it is replaced, with mode 0600. Something that is not a plain file is never replaced.
func TestInitDoesNotOverwrite(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "out")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	args := []string{"-address", "play.example.org", "-who", "friends", "-format", "docker", "-out", dir} // docker: no unit path, runs on Windows too
	if err := os.WriteFile(filepath.Join(dir, signingName), []byte("mine"), 0o600); err != nil {          // the last file init writes
		t.Fatal(err)
	}
	code, _, errOut := initRun(t, "", args...)
	if code != 1 || !strings.Contains(errOut, "already exists") || !strings.Contains(errOut, "-force") {
		t.Fatalf("existing file: exit %d: %q", code, errOut)
	}
	if left, _ := os.ReadDir(dir); len(left) != 1 || initReadFile(t, filepath.Join(dir, signingName)) != "mine" {
		t.Fatalf("a refused init changed the folder: %v", left)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(filepath.Join(dir, signingName), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if code, _, e := initRun(t, "", append(args, "-force")...); code != 0 {
		t.Fatalf("-force: exit %d: %s", code, e)
	}
	if got := initReadFile(t, filepath.Join(dir, signingName)); got == "mine" || !strings.Contains(got, "seed ") {
		t.Fatalf("-force kept the old file: %q", got)
	}
	if left, _ := os.ReadDir(dir); len(left) != 4 {
		t.Fatalf("leftovers after -force: %v", left)
	}
	if runtime.GOOS != "windows" {
		if fi, _ := os.Stat(filepath.Join(dir, signingName)); fi.Mode().Perm() != 0o600 {
			t.Fatalf("mode after -force: %v", fi.Mode().Perm())
		}
		link := filepath.Join(dir, envFileName)
		os.Remove(link)
		if err := os.Symlink(filepath.Join(dir, signingName), link); err != nil {
			t.Fatal(err)
		}
		if code, _, e := initRun(t, "", append(args, "-force")...); code != 1 || !strings.Contains(e, "not a plain file") {
			t.Fatalf("a symlink target: exit %d: %q", code, e)
		}
	}
}

// TestInitSecretsAreModeAndNeverPrinted: every file is mode 0600, the folder is 0700 when init makes it, the signing key and the
// public key are not in anything init prints, and a folder others can enter is refused when a secret would go in it.
func TestInitSecretsAreModeAndNeverPrinted(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no Unix modes")
	}
	root := t.TempDir()
	dir := filepath.Join(root, "new")
	code, stdout, stderr := initRun(t, "", "-address", "play.example.org", "-who", "friends", "-data", "disk", "-out", dir)
	if code != 0 {
		t.Fatal(stderr)
	}
	if fi, err := os.Stat(dir); err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("folder: %v %v", fi, err)
	}
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if fi, _ := e.Info(); fi.Mode().Perm() != 0o600 {
			t.Errorf("%s has mode %v", e.Name(), fi.Mode().Perm())
		}
	}
	k, err := readSigningKey(filepath.Join(dir, signingName))
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"stdout": stdout, "stderr": stderr} {
		for _, secret := range []string{string(k.seed), seedText(k), strings.TrimSpace(k.keyFileLine())} {
			if strings.Contains(text, secret) {
				t.Errorf("%s shows a key", name)
			}
		}
	}
	open := filepath.Join(root, "open")
	if err := os.Mkdir(open, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(open, 0o755); err != nil {
		t.Fatal(err)
	}
	code, _, stderr = initRun(t, "", "-address", "play.example.org", "-who", "friends", "-out", open)
	if code != 1 || !strings.Contains(stderr, "chmod 700") {
		t.Fatalf("a folder others can enter: exit %d: %q", code, stderr)
	}
	if left, _ := os.ReadDir(open); len(left) != 0 {
		t.Fatalf("written into a folder others can enter: %v", left)
	}
	if code, _, e := initRun(t, "", "-address", "play.example.org", "-who", "open", "-out", open); code != 0 {
		t.Fatalf("an open server holds no secret, so any folder will do: %s", e)
	}
}

func seedText(k *signingKey) string {
	return base64.RawURLEncoding.EncodeToString(k.seed)
}

// TestInitSettingsAreRealFlags: every variable init writes is the variable of a flag of the server, by the deploy example's own
// list (scripts/check-deploy.sh keeps that list equal to the flags).
func TestInitSettingsAreRealFlags(t *testing.T) {
	example := initReadFile(t, "../deploy/open-net.env.example")
	known := map[string]bool{}
	for _, l := range strings.Split(example, "\n") {
		if name, _, ok := strings.Cut(strings.TrimPrefix(l, "#"), "="); ok && strings.HasPrefix(name, "OPEN_NET_") {
			known[name] = true
		}
	}
	for _, who := range []string{whoOpen, whoFriends} {
		for _, format := range []string{formatSystemd, formatDocker} {
			if runtime.GOOS == "windows" && who == whoFriends && format == formatSystemd {
				continue // refused on Windows (TestInitEveryAnswerCombinationIsAccepted)
			}
			o, err := initOptions{address: "play.example.org", port: 36100, who: who, data: dataDisk, format: format, out: "/etc/open-net"}.validate()
			if err != nil {
				t.Fatal(err)
			}
			for _, l := range envLines(t, renderEnv(o)) {
				if name, _, _ := strings.Cut(l, "="); !known[name] {
					t.Errorf("%s: %s is not a setting in deploy/open-net.env.example", who+"/"+format, name)
				}
			}
		}
	}
}

// TestInitUnitKeepsDeployHardening: the unit init writes has every sandboxing line of deploy/open-net.service, so the two cannot
// drift apart, and nothing in the unit that deploy's does not have except the lines init adds on purpose.
func TestInitUnitKeepsDeployHardening(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a friends-only systemd unit is refused on Windows: init runs on the server")
	}
	deploy := strings.Split(initReadFile(t, "../deploy/open-net.service"), "\n")
	o, err := initOptions{address: "play.example.org", port: 36100, who: whoFriends, data: dataDisk, format: formatSystemd, out: "/etc/open-net"}.validate()
	if err != nil {
		t.Fatal(err)
	}
	unit := renderUnit(o)
	have := map[string]bool{}
	for _, l := range strings.Split(unit, "\n") {
		have[l] = true
	}
	for _, l := range deploy {
		if l == "" || strings.HasPrefix(l, "#") || strings.HasPrefix(l, "EnvironmentFile=") || strings.HasPrefix(l, "StateDirectory=") {
			continue
		}
		if !have[l] {
			t.Errorf("deploy/open-net.service has %q, the unit init writes does not", l)
		}
	}
	added := map[string]bool{"EnvironmentFile=/etc/open-net/open-net.env": true, "StateDirectory=psnr": true,
		"LoadCredential=pass-keys:/etc/open-net/" + keysFileName: true}
	deployHas := map[string]bool{}
	for _, l := range deploy {
		deployHas[l] = true
	}
	for _, l := range strings.Split(unit, "\n") {
		if l != "" && !strings.HasPrefix(l, "#") && !deployHas[l] && !added[l] {
			t.Errorf("the unit init writes has %q, which deploy/open-net.service lacks", l)
		}
	}
}

// TestCheckPublicHost keeps the address rules: each answer here is what the app's add link (app/internal/addlink.Host) says too;
// the test in the app module runs both over one table.
func TestCheckPublicHost(t *testing.T) {
	ok := map[string]string{
		"play.example.org": "play.example.org", "PLAY.Example.ORG.": "play.example.org", "203.0.113.7": "203.0.113.7",
		"2001:db8::1": "2001:db8::1", "[2001:db8::1]": "2001:db8::1", "localhost": "localhost", "a-b.c1.io": "a-b.c1.io",
	}
	for in, want := range ok {
		if got, err := checkPublicHost(in); err != nil || got != want {
			t.Errorf("%q: %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range SharedBadHosts {
		if got, err := checkPublicHost(in); err == nil {
			t.Errorf("%q accepted as %q", in, got)
		}
	}
}

// SharedBadHosts are answers that must be refused; the app module's test uses the same list through the binary.
var SharedBadHosts = []string{"", " ", "a b", "-a.example.org", "a-.example.org", "a..b", ".", "127.1", "2130706433", "0x7f000001", "010.0.0.1",
	"example.org/path", "example.org:80", "user@example.org", "ex_ample.org", "exämple.org", "[example.org]", "[1.2.3.4]", "fe80::1%eth0", "1.2.3.4.5", "example.123", "0x7f.example.org", "010.example.org",
	strings.Repeat(strings.Repeat("a", 63)+".", 3) + strings.Repeat("a", 63), strings.Repeat("a", 64) + ".org", strings.Repeat("a.", 130) + "org"}

// TestJoinLinkShape: the link carries the address and port and an optional label, in this order and no other field.
func TestJoinLinkShape(t *testing.T) {
	for _, c := range []struct{ host, label, want string }{
		{"play.example.org", "", "open-net://add?server=play.example.org&port=36100"},
		{"play.example.org", "Friday crew", "open-net://add?server=play.example.org&port=36100&name=Friday+crew"},
		{"2001:db8::1", "", "open-net://add?server=2001%3Adb8%3A%3A1&port=36100"},
	} {
		if got := joinLink(c.host, 36100, c.label); got != c.want {
			t.Errorf("joinLink(%q, %q) = %q, want %q", c.host, c.label, got, c.want)
		}
	}
	if _, err := checkLabel("bad\x07"); err == nil {
		t.Error("a control character in the label was accepted")
	}
	if _, err := checkLabel(strings.Repeat("x", 65)); err == nil {
		t.Error("a label of 65 characters was accepted")
	}
}

// TestSigningKeyFile: the file round-trips, a pass made from it is one the server accepts at its settings, and a file that is
// wrong in any way is refused with its name and not its content.
func TestSigningKeyFile(t *testing.T) {
	k, err := newSigningKey("play.example.org:36100")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "key")
	if err := os.WriteFile(p, []byte(k.encode()), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := readSigningKey(p)
	if err != nil || got.kid != k.kid || got.audience != k.audience || !bytes.Equal(got.seed, k.seed) {
		t.Fatalf("round trip: %+v, %v", got, err)
	}
	now := time.Now()
	pass, err := got.mintPass(friendSub("42"), now, 30*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	cl, why, err := k.config().checkPass([]byte(pass), now)
	if err != nil || cl.sub != "github:42" || cl.scopes != scopeConnect|scopeRelay || cl.exp != now.Add(30*time.Minute).Unix() {
		t.Fatalf("the server's check: %+v %s %v", cl, why, err)
	}
	other, _ := newSigningKey("other.example.org:36100")
	if _, why, err := other.config().checkPass([]byte(pass), now); err == nil {
		t.Fatal("a pass was accepted by a server with another key and audience")
	} else if why == "" {
		t.Fatal("no reason")
	}
	if _, err := k.mintPass("github:42", now, 2*time.Hour); err == nil {
		t.Error("a pass of two hours was made")
	}
	if _, err := k.mintPass("github:042", now, time.Hour); err == nil {
		t.Error("a friend number with a leading zero was accepted")
	}
	if _, err := k.mintPass("github:1", now, 0); err == nil {
		t.Error("a pass of no life was made")
	}
	for name, body := range map[string]string{
		"empty": "", "no seed": "kid k1\nissuer a\naudience b\n", "short seed": "kid k1\nissuer a\naudience b\nseed AAAA\n",
		"duplicate": strings.Replace(k.encode(), "kid ", "kid x\nkid ", 1), "unknown": k.encode() + "extra 1\n", "bad kid": strings.Replace(k.encode(), "kid "+k.kid, "kid a b", 1),
	} {
		q := filepath.Join(dir, strings.ReplaceAll(name, " ", "-"))
		os.WriteFile(q, []byte(body), 0o600)
		if _, err := readSigningKey(q); err == nil {
			t.Errorf("%s: accepted", name)
		} else if strings.Contains(err.Error(), "seed AAAA") || strings.Contains(err.Error(), string(k.seed)) {
			t.Errorf("%s: the error holds file content: %v", name, err)
		}
	}
	if runtime.GOOS != "windows" {
		wide := filepath.Join(dir, "wide")
		os.WriteFile(wide, []byte(k.encode()), 0o644)
		os.Chmod(wide, 0o644)
		if _, err := readSigningKey(wide); err == nil || !strings.Contains(err.Error(), "chmod 600") {
			t.Fatalf("a signing key others can read: %v", err)
		}
	}
}

// TestInitSystemdOutPath: a friends-only systemd unit loads pass-keys from the -out folder by its full path, so that path
// must be one systemd reads as written: a % (a unit specifier), a newline or a space is refused before anything is written,
// and a plain path reaches the LoadCredential line exactly. The comment beside it says where the file is read from.
func TestInitSystemdOutPath(t *testing.T) {
	base := []string{"-address", "play.example.org", "-who", "friends", "-data", "memory", "-format", "systemd"}
	root := t.TempDir()
	if runtime.GOOS == "windows" { // a drive path is no Unix path: refused, nothing made
		out := filepath.Join(root, "keys")
		if code, _, stderr := initRun(t, "", append(append([]string{}, base...), "-out", out)...); code == 0 || !strings.Contains(stderr, "LoadCredential") {
			t.Fatalf("exit %d: %q", code, stderr)
		}
		if _, err := os.Lstat(out); !os.IsNotExist(err) {
			t.Fatalf("the folder was made although it was refused (%v)", err)
		}
		return
	}
	for _, bad := range []string{"o%n", "o\nExecStartPre=/bin/true", "my keys"} {
		out := filepath.Join(root, bad)
		code, _, stderr := initRun(t, "", append(append([]string{}, base...), "-out", out)...)
		if code == 0 || !strings.Contains(stderr, "LoadCredential") {
			t.Fatalf("-out %q: exit %d, %q", bad, code, stderr)
		}
		if _, err := os.Lstat(out); !os.IsNotExist(err) {
			t.Fatalf("-out %q: the folder was made although it was refused (%v)", bad, err)
		}
	}
	out := filepath.Join(root, "keys")
	if code, _, stderr := initRun(t, "", append(append([]string{}, base...), "-out", out)...); code != 0 {
		t.Fatal(stderr)
	}
	unit, err := os.ReadFile(filepath.Join(out, unitFileName))
	if err != nil {
		t.Fatal(err)
	}
	if want := "\nLoadCredential=" + keysFileName + ":" + filepath.ToSlash(filepath.Join(out, keysFileName)) + "\n"; !strings.Contains(string(unit), want) {
		t.Fatalf("no %q in the unit:\n%s", want, unit)
	}
	if strings.Contains(string(unit), "for example /etc/open-net/"+keysFileName) || !strings.Contains(string(unit), "change the path") {
		t.Fatalf("the comment does not say the path is the -out folder's:\n%s", unit)
	}
}

// TestWriteFilesForceIsAllOrNothing: with -force, a failure while files are swapped in leaves every old file as it was and
// no new or leftover file; without the failure every file is replaced and nothing else is left.
func TestWriteFilesForceIsAllOrNothing(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"a", "b"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("old "+n), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	files := []outFile{{name: "a", body: "new a"}, {name: "b", body: "new b"}, {name: "c", body: "new c"}}
	look := func() string {
		var s []string
		ents, _ := os.ReadDir(dir)
		for _, e := range ents {
			b, _ := os.ReadFile(filepath.Join(dir, e.Name()))
			s = append(s, e.Name()+"="+string(b))
		}
		return strings.Join(s, ",")
	}
	renameFile = func(from, to string) error {
		if filepath.Base(from) == "b.new" {
			return errors.New("planted rename failure")
		}
		return os.Rename(from, to)
	}
	err := writeFiles(dir, files, true)
	renameFile = os.Rename
	if err == nil || !strings.Contains(err.Error(), "planted") {
		t.Fatalf("the failed swap was not reported: %v", err)
	}
	if got := look(); got != "a=old a,b=old b" {
		t.Fatalf("after a failed swap the folder holds %s, want the old a and b only", got)
	}
	// A NAME.new left from an interrupted run stops it before anything changes, with a message that names the file.
	if err := os.WriteFile(filepath.Join(dir, "b.new"), []byte("stale"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeFiles(dir, files, true); err == nil || !strings.Contains(err.Error(), "b.new exists") {
		t.Fatalf("a stale b.new: %v", err)
	}
	if got := look(); got != "a=old a,b=old b,b.new=stale" {
		t.Fatalf("after a stale b.new the folder holds %s", got)
	}
	os.Remove(filepath.Join(dir, "b.new"))
	if err := writeFiles(dir, files, true); err != nil {
		t.Fatal(err)
	}
	if got := look(); got != "a=new a,b=new b,c=new c" {
		t.Fatalf("after a replace the folder holds %s", got)
	}
}
