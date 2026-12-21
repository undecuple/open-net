package main

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// TestMessageTypesInTypeMap reads the message types from the server's sources (msg… = 0xNN) and checks them against the
// type map in docs/protocol.md (section 4.4): every type the server knows lies in a range the map lists, and every range
// starts and ends on a type the server knows. A new request or push left out of the map, or a range that runs past the
// last type, fails here.
func TestMessageTypesInTypeMap(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	types := map[int]string{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range regexp.MustCompile(`(?m)^\s*(msg\w+)\s*=\s*0x([0-9A-Fa-f]{2})\b`).FindAllSubmatch(b, -1) {
			n, _ := strconv.ParseInt(string(m[2]), 16, 0)
			types[int(n)] = string(m[1])
		}
	}
	if len(types) < 30 {
		t.Fatalf("found only %d message types in the server sources", len(types))
	}
	doc, err := os.ReadFile("../docs/protocol.md")
	if err != nil {
		t.Fatal(err)
	}
	// A Windows checkout may turn the file's line feeds into CR LF; the map is the same.
	doc = bytes.ReplaceAll(doc, []byte("\r\n"), []byte("\n"))
	section := regexp.MustCompile(`(?s)### 4\.4 Type map\n(.*?)\n\n[^|]`).FindSubmatch(doc)
	if section == nil {
		t.Fatal("no section 4.4 type map in docs/protocol.md")
	}
	covered := map[int]bool{}
	hex := func(s string) int { n, _ := strconv.ParseInt(strings.TrimPrefix(s, "0x"), 16, 0); return int(n) }
	for _, row := range strings.Split(string(section[1]), "\n") {
		cells := strings.Split(row, "|")
		if len(cells) < 3 || !strings.Contains(cells[1], "0x") {
			continue
		}
		for _, part := range strings.Split(cells[1], ",") {
			ends := regexp.MustCompile(`0x[0-9A-Fa-f]{2}`).FindAllString(part, -1)
			if len(ends) == 0 {
				continue
			}
			lo, hi := hex(ends[0]), hex(ends[len(ends)-1])
			for _, end := range []int{lo, hi} {
				if _, ok := types[end]; !ok {
					t.Errorf("the type map's range %s starts or ends on 0x%02X, which the server does not define", strings.TrimSpace(part), end)
				}
			}
			for n := lo; n <= hi; n++ {
				covered[n] = true
			}
		}
	}
	for n, name := range types {
		if !covered[n] {
			t.Errorf("%s (0x%02X) is in no range of the type map in docs/protocol.md section 4.4", name, n)
		}
	}
}
