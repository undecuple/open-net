package main

import (
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// openPty opens a new pseudo-terminal pair, or skips the test where the system has none.
func openPty(t *testing.T) (master, slave *os.File) {
	t.Helper()
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR, 0)
	if err != nil {
		t.Skipf("no pseudo-terminal: %v", err)
	}
	var unlock int32
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, master.Fd(), syscall.TIOCSPTLCK, uintptr(unsafe.Pointer(&unlock))); e != 0 {
		master.Close()
		t.Skipf("pseudo-terminal unlock: %v", e)
	}
	var n uint32
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, master.Fd(), syscall.TIOCGPTN, uintptr(unsafe.Pointer(&n))); e != 0 {
		master.Close()
		t.Skipf("pseudo-terminal number: %v", e)
	}
	slave, err = os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		master.Close()
		t.Skipf("pseudo-terminal: %v", err)
	}
	return master, slave
}

// TestHostAsABackgroundJobKeepsServing: `open-net host &` in an interactive shell (job control on, stdin the terminal) reads
// a terminal it does not own. That must not stop it (SIGTTIN): it keeps answering players. The shell here is sh with set -m
// on a pseudo-terminal of its own, as a terminal session would be.
func TestHostAsABackgroundJobKeepsServing(t *testing.T) {
	if testing.Short() {
		t.Skip("starts the server in a subprocess")
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	master, slave := openPty(t)
	defer master.Close()
	port := freeTCPPort(t)
	args := strings.Join([]string{"host", "-ignore-env", "-listen", "127.0.0.1", "-port", strconv.Itoa(port)}, "\x1f")
	cmd := exec.Command(sh, "-c", `set -m; "$0" -test.run='^TestMainProcess$' & echo "pid=$!"; wait`, os.Args[0])
	cmd.Env = append(cleanEnv(), "OPEN_NET_TEST_MAIN=1", "OPEN_NET_TEST_ARGS="+args)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	slave.Close()
	out := &syncBuf{}
	go func() {
		b := make([]byte, 4096)
		for {
			n, err := master.Read(b)
			out.Write(b[:n])
			if err != nil {
				return
			}
		}
	}()
	pid := 0
	t.Cleanup(func() {
		if pid > 0 {
			syscall.Kill(pid, syscall.SIGKILL) // the host this test started
		}
		cmd.Process.Kill()
		cmd.Wait()
	})
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) && (pid == 0 || !strings.Contains(out.String(), "Join link")) {
		if m := regexp.MustCompile(`pid=(\d+)`).FindStringSubmatch(out.String()); m != nil {
			pid, _ = strconv.Atoi(m[1])
		}
		time.Sleep(20 * time.Millisecond)
	}
	if pid == 0 || !strings.Contains(out.String(), "Join link") {
		t.Fatalf("host did not start as a background job:\n%s", out.String())
	}
	time.Sleep(time.Second) // its console has tried to read the terminal by now
	stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		// A job the terminal stopped can be hung up and end once its process group is orphaned.
		t.Fatalf("the background host has gone (%v): reading the terminal stopped it, or it stopped serving:\n%s", err, out.String())
	}
	if f := strings.Fields(string(stat[strings.LastIndexByte(string(stat), ')')+1:])); len(f) > 0 && (f[0] == "T" || f[0] == "t") {
		t.Fatalf("the background host is stopped (state %s): reading the terminal stopped it", f[0])
	}
	c := dialRaw(t, "127.0.0.1:"+strconv.Itoa(port))
	c.conn.SetDeadline(time.Now().Add(3 * time.Second))
	helloAck(t, c, "guest")
}
