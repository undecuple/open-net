package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestCClientFuzz builds the mutation fuzzers of the C client (client/fuzz_wire.c, fuzz_peer.c, fuzz_room.c and
// fuzz_lockstep.c) with AddressSanitizer and UndefinedBehaviorSanitizer and runs each for a fixed number of iterations on two
// seeds. They feed mutated bytes to the code that runs in the game's process: the server frame reader and every payload
// decoder, the relay and probe datagrams, the text parsers, the pair and room kits' datagram handlers and the lockstep kit's
// parser, and check what each must promise (see the header of each file). OPEN_NET_FUZZ_ITERATIONS raises the count for a long
// run (for example 2000000); a failing run is replayed with "fuzz_x N SEED" as printed.
func TestCClientFuzz(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the fuzzers use POSIX sockets and GNU sanitizers")
	}
	cc := ""
	for _, name := range []string{"gcc", "cc", "clang"} {
		if p, err := exec.LookPath(name); err == nil {
			cc = p
			break
		}
	}
	if cc == "" {
		t.Skip("no C compiler on PATH")
	}
	san := []string{"-fsanitize=address,undefined", "-fno-sanitize-recover=all", "-g", "-O1"}
	// a compiler without the sanitizer runtime cannot build them: skip, do not fail
	probe := filepath.Join(t.TempDir(), "probe.c")
	if err := os.WriteFile(probe, []byte("int main(void){return 0;}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(cc, append(append([]string{}, san...), probe, "-o", filepath.Join(t.TempDir(), "probe"))...).CombinedOutput(); err != nil {
		t.Skipf("the compiler cannot build with the sanitizers: %v\n%s", err, out)
	}
	iterations := ""
	if v := os.Getenv("OPEN_NET_FUZZ_ITERATIONS"); v != "" {
		if _, err := strconv.Atoi(v); err != nil {
			t.Fatalf("OPEN_NET_FUZZ_ITERATIONS %q: want a number", v)
		}
		iterations = v
	}
	targets := []struct {
		name   string
		extra  []string
		count  string
		wanted string
	}{
		{"fuzz_wire", nil, "20000", "fuzz_wire: passed"},
		{"fuzz_peer", nil, "30000", "fuzz_peer: passed"},
		{"fuzz_room", nil, "30000", "fuzz_room: passed"},
		{"fuzz_lockstep", []string{"psnr_pair.c", "psnr_peer.c", "psnr.c"}, "50000", "fuzz_lockstep: passed"},
	}
	for _, tg := range targets {
		t.Run(tg.name, func(t *testing.T) {
			exe := filepath.Join(t.TempDir(), tg.name)
			args := append([]string{"-std=gnu11", "-Wall", "-Wextra", "-Wno-unused-function", "-pthread", "-I../client"}, san...)
			args = append(args, "../client/"+tg.name+".c")
			for _, e := range tg.extra {
				args = append(args, "../client/"+e)
			}
			args = append(args, "-o", exe)
			if out, err := exec.Command(cc, args...).CombinedOutput(); err != nil {
				t.Fatalf("build %s: %v\n%s", tg.name, err, out)
			}
			n := tg.count
			if iterations != "" {
				n = iterations
			}
			for _, seed := range []string{"1", "2"} {
				ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
				out, err := exec.CommandContext(ctx, exe, n, seed).CombinedOutput()
				cancel()
				if err != nil || !strings.Contains(string(out), tg.wanted) {
					t.Fatalf("%s %s %s: %v\n%s\nreplay: %s %s %s", tg.name, n, seed, err, out, tg.name, n, seed)
				}
			}
		})
	}
}
