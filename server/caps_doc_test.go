package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// TestCapsBitsDocumented reads the capability bits from the server's sources (cap… = 1 << N) and checks that docs/protocol.md names every one: a row
// in the GET_CAPS table (section 6.3) with its number and value, and the compatibility rules (point 6 of section 13)
// calling only the bits above the highest one reserved. A new bit that is not written down, or a rule that still
// reserves a bit the server sets, fails here.
func TestCapsBitsDocumented(t *testing.T) {
	// Bits may be declared outside caps.go (a feature's own file), so read every non-test source in the package.
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var src []byte
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		src = append(append(src, b...), '\n')
	}
	doc, err := os.ReadFile("../docs/protocol.md")
	if err != nil {
		t.Fatal(err)
	}
	bits := map[int]string{}
	for _, m := range regexp.MustCompile(`(?m)^\s*(?:const\s+)?(cap\w+)\s*=\s*1 << (\d+)`).FindAllSubmatch(src, -1) {
		n, _ := strconv.Atoi(string(m[2]))
		bits[n] = string(m[1])
	}
	if len(bits) == 0 {
		t.Fatal("no capability bits found in the server sources")
	}
	high := -1
	for n, name := range bits {
		row := regexp.MustCompile(fmt.Sprintf(`(?m)^\| %d \| 0x0*%X \| `, n, 1<<n))
		if !row.Match(doc) {
			t.Errorf("%s (bit %d, 0x%X) has no row in protocol.md's GET_CAPS table", name, n, 1<<n)
		}
		high = max(high, n)
	}
	m := regexp.MustCompile(`CAPS bits (\d+) and\s+up\b`).FindSubmatch(doc)
	if m == nil {
		t.Fatal(`protocol.md no longer says which CAPS bits are reserved ("CAPS bits N and up")`)
	}
	if got, _ := strconv.Atoi(string(m[1])); got != high+1 {
		t.Errorf("protocol.md reserves CAPS bits %d and up, but the server sets bits up to %d: want %d and up", got, high, high+1)
	}
}
