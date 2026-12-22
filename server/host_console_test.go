package main

// Tests for host's console (hostcmd.go hostConsole): a line too long to keep is skipped with a note and the next line still
// works, and the end of input says that typing is off and how passes can still be made.

import (
	"bufio"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

func consoleKey(t *testing.T) *signingKey {
	t.Helper()
	k, err := newSigningKey("play.example.org:36100")
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// TestHostConsoleSkipsALongLine: a line longer than the console keeps is skipped with a note; the next "pass" still works.
func TestHostConsoleSkipsALongLine(t *testing.T) {
	out := &syncBuf{}
	hostConsole(strings.NewReader(strings.Repeat("x", 70000)+"\npass\n"), out, consoleKey(t), dataMemory)
	s := out.String()
	if !strings.Contains(s, "too long") {
		t.Fatalf("no note about the long line:\n%s", s)
	}
	if !regexp.MustCompile(`(?m)^v1\.\S+$`).MatchString(s) {
		t.Fatalf("no pass after the long line:\n%s", s)
	}
}

// TestHostConsoleSaysWhenInputEnds: at the end of input the console says that typing is off. With a data folder it names
// the command and key file that still make passes; in memory it says no more passes can be made in this run.
func TestHostConsoleSaysWhenInputEnds(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "host")
	for _, c := range []struct {
		data string
		want string
	}{
		{dir, "open-net pass -key " + filepath.Join(dir, signingName)},
		{dataMemory, "no more passes can be made"},
	} {
		out := &syncBuf{}
		hostConsole(strings.NewReader("pass"), out, consoleKey(t), c.data) // a last line with no newline still counts
		s := out.String()
		if !regexp.MustCompile(`(?m)^v1\.\S+$`).MatchString(s) || !strings.Contains(s, "Input closed") || !strings.Contains(s, c.want) {
			t.Fatalf("-data %s: want a pass, then the closed note with %q:\n%s", c.data, c.want, s)
		}
	}
}

// hostProc is `open-net host` run as the real program, in a subprocess of the test binary.
type hostProc struct {
	cmd  *exec.Cmd
	out  *syncBuf
	port int
}

// startHostProc runs `open-net host` with stdin and waits for its join link. It is killed at the end of the test.
func startHostProc(t *testing.T, stdin *os.File, args ...string) *hostProc {
	t.Helper()
	if testing.Short() {
		t.Skip("starts the server in a subprocess")
	}
	all := append([]string{"host", "-ignore-env", "-listen", "127.0.0.1", "-port", strconv.Itoa(freeTCPPort(t))}, args...)
	cmd := exec.Command(os.Args[0], "-test.run=^TestMainProcess$")
	cmd.Env = append(cleanEnv(), "OPEN_NET_TEST_MAIN=1", "OPEN_NET_TEST_ARGS="+strings.Join(all, "\x1f"))
	p := &hostProc{cmd: cmd, out: &syncBuf{}}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, p.out, p.out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	s := p.waitFor(t, "Join link: ")
	m := regexp.MustCompile(`port=(\d+)`).FindStringSubmatch(s)
	if m == nil {
		t.Fatalf("no port in the link:\n%s", s)
	}
	p.port, _ = strconv.Atoi(m[1])
	return p
}

func (p *hostProc) waitFor(t *testing.T, sub string) string {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if s := p.out.String(); strings.Contains(s, sub) {
			return s
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("no %q from open-net host after 20s:\n%s", sub, p.out.String())
	return ""
}

// serves says HELLO to the host and fails the test if no answer comes in three seconds.
func (p *hostProc) serves(t *testing.T) {
	t.Helper()
	c := dialRaw(t, "127.0.0.1:"+strconv.Itoa(p.port))
	c.conn.SetDeadline(time.Now().Add(3 * time.Second))
	helloAck(t, c, "guest")
}

// TestHostWithStdinFromDevNull: with no input (systemd, nohup) host says that typing is off and keeps serving.
func TestHostWithStdinFromDevNull(t *testing.T) {
	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()
	p := startHostProc(t, null)
	p.waitFor(t, "Input closed")
	p.serves(t)
}

// TestHostWithStdinFromAPipe: "pass" written into a pipe prints a pass; when the pipe closes host says so and keeps serving.
func TestHostWithStdinFromAPipe(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	p := startHostProc(t, r)
	if _, err := io.WriteString(w, "pass\n"); err != nil {
		t.Fatal(err)
	}
	p.waitFor(t, "Pass for friend")
	if strings.Contains(p.out.String(), "Input closed") {
		t.Fatalf("input closed while the pipe is open:\n%s", p.out.String())
	}
	w.Close()
	p.waitFor(t, "Input closed")
	p.serves(t)
	sc := bufio.NewScanner(strings.NewReader(p.out.String()))
	for sc.Scan() {
		if strings.HasPrefix(sc.Text(), "v1.") {
			return
		}
	}
	t.Fatalf("no pass line:\n%s", p.out.String())
}
