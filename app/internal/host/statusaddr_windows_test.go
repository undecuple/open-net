package host

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// While the file is held open with no sharing, as a rename holds it, Windows refuses the reader's open. That is the
// server still writing the file, not an unusable address: the read says "not yet", and the next one finds the address.
func TestReadStatusAddressWhileFileIsLocked(t *testing.T) {
	path := filepath.Join(t.TempDir(), "status-addr")
	if err := os.WriteFile(path, []byte("127.0.0.1:40123\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ|windows.DELETE, 0, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Open(path); !notWrittenYet(err) {
		windows.CloseHandle(h)
		t.Fatalf("open of a locked file gave %v, which notWrittenYet does not cover", err)
	}
	got, err := readStatusAddress(path)
	windows.CloseHandle(h)
	if got != "" || !errors.Is(err, errAddrFileLocked) {
		t.Fatalf("locked file: got %q, %v; want \"\" and errAddrFileLocked (not written yet)", got, err)
	}
	got, err = readStatusAddress(path)
	if got != "127.0.0.1:40123" || err != nil {
		t.Fatalf("after the lock: got %q, %v", got, err)
	}
}

// holdLocked opens path with no sharing and keeps it open until the process ends, as fakeChild's locked mode needs.
func holdLocked(path string) bool {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return false
	}
	_, err = windows.CreateFile(name, windows.GENERIC_READ|windows.DELETE, 0, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	return err == nil
}

// TestStartReportsUnreadableStatusAddress: a status address file that stays locked until the start timeout is reported
// as unreadable, not as a plain timeout, and the child is stopped.
func TestStartReportsUnreadableStatusAddress(t *testing.T) {
	saved := startTimeout
	startTimeout = 500 * time.Millisecond
	defer func() { startTimeout = saved }()
	t.Setenv("HOSTTEST_FAKE_CHILD", "locked")
	m := New(selfBinary(t))
	defer m.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err := m.Start(ctx, "127.0.0.1:1", false)
	if err == nil || err.Error() != "server's status address file could not be read" {
		t.Fatalf("Start: %v, want the unreadable status address file", err)
	}
	m.mu.Lock()
	running := m.cmd != nil
	m.mu.Unlock()
	if running || m.View().Running {
		t.Fatal("the child is still running after the refusal")
	}
}
