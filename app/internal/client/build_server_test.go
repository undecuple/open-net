package client

import (
	"os"
	"path/filepath"
	"testing"
)

// writeModule writes a one-package module with server/main.go holding src.
func writeModule(t *testing.T, src string) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "server"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"go.mod": "module example.test/srv\n\ngo 1.22\n", "server/main.go": src} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// TestBuildServerFailsOnBrokenSource: a server that does not build fails the
// package instead of skipping every test that needs it, while a missing source
// still only skips.
func TestBuildServerFailsOnBrokenSource(t *testing.T) {
	if testing.Short() {
		t.Skip("runs go build")
	}
	bin, skip, fail := buildServer(writeModule(t, "package main\n\nfunc main() { this does not compile }\n"), t.TempDir())
	if fail == "" || skip != "" || bin != "" {
		t.Errorf("broken source: bin %q, skip %q, fail %q; want a failure", bin, skip, fail)
	}
	bin, skip, fail = buildServer(writeModule(t, "package main\n\nfunc main() {}\n"), t.TempDir())
	if fail != "" || skip != "" || bin == "" {
		t.Errorf("good source: bin %q, skip %q, fail %q; want a binary", bin, skip, fail)
	}
	if _, err := os.Stat(bin); err != nil {
		t.Errorf("good source: %v", err)
	}
	bin, skip, fail = buildServer(t.TempDir(), t.TempDir())
	if skip == "" || fail != "" || bin != "" {
		t.Errorf("no source: bin %q, skip %q, fail %q; want a skip", bin, skip, fail)
	}
}
