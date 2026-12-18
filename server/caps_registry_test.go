package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// One table of the GET_CAPS bits, checked against every place that names them: the server's constants, the Go client's
// constants, the C header, the Python client, and the tables in docs/protocol.md, docs/api.md and docs/sdk-guide.md.
// A new bit is added here first; a source that disagrees, names a bit the table lacks, or leaves a stale "reserved"
// line behind fails the test with the source and the bit. capRegistryProblems takes the file contents so that
// TestCapsRegistryDetectsFaults can plant a fault in each source and require the test to notice it.

type capRow struct {
	bit    uint
	server uint32 // the server's own constant, so a wrong value there shows up as a mismatch
	goName string // app/internal/client/messages.go; "" when that client does not name the bit
	cName  string // client/psnr.h
	pyName string // client/python/psnr_client.py; "" when it does not name the bit
	proto  string // the Name column of docs/protocol.md
	api    string // the Name column of docs/api.md
}

var capRegistry = []capRow{
	{0, capRooms, "", "PSNR_CAP_ROOMS", "", "rooms", "rooms"},
	{1, capScores, "", "PSNR_CAP_SCORES", "", "scores", "scores"},
	{2, capRoomCodes, "", "PSNR_CAP_ROOM_CODES", "", "room codes", "room codes"},
	{3, capPeerKeys, "CapPeerKeys", "PSNR_CAP_PEER_KEYS", "CAP_PEER_KEYS", "peer keys", "peer keys"},
	{4, capProbe, "", "PSNR_CAP_PROBE", "", "probe", "probe"},
	{5, capRelay, "CapRelay", "PSNR_CAP_RELAY", "", "relay", "relay"},
	{6, capDiscover, "", "PSNR_CAP_DISCOVER", "", "discover", "discover"},
	{7, capPassRelay, "", "PSNR_CAP_PASS_RELAY", "", "pass needed for relay", "pass for relay"},
	{8, capCompatKey, "CapCompatKey", "PSNR_CAP_COMPAT_KEY", "CAP_COMPAT_KEY", "compatibility keys", "compatibility keys"},
	{9, capNotice, "CapNotice", "PSNR_CAP_NOTICE", "CAP_NOTICE", "notice", "notice"},
	{10, capMatching2, "CapMatching2", "PSNR_CAP_MATCHING2", "CAP_MATCHING2", "matching2 calls", "matching2 calls"},
	{11, capInvites, "CapInvites", "PSNR_CAP_INVITES", "CAP_INVITES", "invites", "invites"},
	{12, capSearchFilter, "CapSearchFilter", "PSNR_CAP_SEARCH_FILTER", "CAP_SEARCH_FILTER", "search filter", "search filter"},
	{13, capScoreLatest, "CapScoreLatest", "PSNR_CAP_SCORE_LATEST", "CAP_SCORE_LATEST", "latest score", "latest score"},
	{14, capUsersRoom, "CapUsersRoom", "PSNR_CAP_USERS_ROOM", "CAP_USERS_ROOM", "users with room", "users with room"},
}

// capSources are the files the registry is checked against, by path relative to the server directory.
var capSourcePaths = map[string]string{
	"go client":    "../app/internal/client/messages.go",
	"C header":     "../client/psnr.h",
	"Python":       "../client/python/psnr_client.py",
	"protocol.md":  "../docs/protocol.md",
	"api.md":       "../docs/api.md",
	"sdk-guide.md": "../docs/sdk-guide.md",
}

func capRegistryProblems(src map[string]string) []string {
	var out []string
	bad := func(source, format string, a ...any) {
		out = append(out, source+": "+fmt.Sprintf(format, a...))
	}
	maxBit := uint(0)
	byBit := map[uint]capRow{}
	for _, r := range capRegistry {
		if _, dup := byBit[r.bit]; dup {
			bad("registry", "bit %d twice", r.bit)
		}
		byBit[r.bit] = r
		if r.bit > maxBit {
			maxBit = r.bit
		}
		if r.server != 1<<r.bit {
			bad("server", "bit %d (%s): the constant is %#x, want %#x", r.bit, r.proto, r.server, uint32(1)<<r.bit)
		}
	}
	for b := uint(0); b <= maxBit; b++ {
		if _, ok := byBit[b]; !ok {
			bad("registry", "bit %d has no row; bits are assigned in order", b)
		}
	}
	reserved := fmt.Sprintf("%d and up", maxBit+1)

	// Go client: every Cap* constant in the file is a table row with the same value.
	goVals := map[string]uint64{}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "messages.go", src["go client"], 0)
	if err != nil {
		bad("go client", "does not parse: %v", err)
	} else {
		for _, d := range f.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || gd.Tok != token.CONST {
				continue
			}
			for _, sp := range gd.Specs {
				vs := sp.(*ast.ValueSpec)
				for i, n := range vs.Names {
					if !strings.HasPrefix(n.Name, "Cap") || len(n.Name) < 4 || n.Name[3] < 'A' || n.Name[3] > 'Z' || i >= len(vs.Values) {
						continue
					}
					bl, ok := shiftBit(vs.Values[i])
					if !ok {
						bad("go client", "%s is not written as 1 << n", n.Name)
						continue
					}
					goVals[n.Name] = bl
				}
			}
		}
	}
	for _, r := range capRegistry {
		v, has := goVals[r.goName]
		switch {
		case r.goName != "" && !has:
			bad("go client", "bit %d: %s is missing", r.bit, r.goName)
		case has && v != uint64(r.bit):
			bad("go client", "%s is bit %d, want %d", r.goName, v, r.bit)
		}
	}
	known := map[string]bool{}
	for _, r := range capRegistry {
		known[r.goName] = true
	}
	for n := range goVals {
		if !known[n] {
			bad("go client", "%s is not in the registry", n)
		}
	}

	// C header: every PSNR_CAP_* enumerator (not the PSNR_CAP_ prefix inside other names) with `1u << n`.
	cRe := regexp.MustCompile(`(?m)^\s*(PSNR_CAP_[A-Z0-9_]+)\s*=\s*1u\s*<<\s*(\d+)`)
	cVals := map[string]uint64{}
	for _, m := range cRe.FindAllStringSubmatch(src["C header"], -1) {
		n, _ := strconv.ParseUint(m[2], 10, 8)
		cVals[m[1]] = n
	}
	for _, r := range capRegistry {
		v, has := cVals[r.cName]
		switch {
		case !has:
			bad("C header", "bit %d: %s is missing", r.bit, r.cName)
		case v != uint64(r.bit):
			bad("C header", "%s is bit %d, want %d", r.cName, v, r.bit)
		}
		delete(cVals, r.cName)
	}
	for n := range cVals {
		bad("C header", "%s is not in the registry", n)
	}

	// Python: lines `CAP_A, CAP_B = 1 << a, 1 << b`.
	pyRe := regexp.MustCompile(`(?m)^((?:CAP_[A-Z0-9_]+(?:,\s*)?)+)\s*=\s*((?:1\s*<<\s*\d+(?:,\s*)?)+)\s*$`)
	pyVals := map[string]uint64{}
	for _, m := range pyRe.FindAllStringSubmatch(src["Python"], -1) {
		names := strings.Split(strings.ReplaceAll(m[1], " ", ""), ",")
		vals := strings.Split(m[2], ",")
		if len(names) != len(vals) {
			bad("Python", "%q has %d names and %d values", m[0], len(names), len(vals))
			continue
		}
		for i, n := range names {
			n = strings.TrimSpace(n)
			v, _ := strconv.ParseUint(strings.TrimSpace(strings.SplitN(vals[i], "<<", 2)[1]), 10, 8)
			pyVals[n] = v
		}
	}
	for _, r := range capRegistry {
		v, has := pyVals[r.pyName]
		switch {
		case r.pyName != "" && !has:
			bad("Python", "bit %d: %s is missing", r.bit, r.pyName)
		case has && v != uint64(r.bit):
			bad("Python", "%s is bit %d, want %d", r.pyName, v, r.bit)
		}
		delete(pyVals, r.pyName)
	}
	for n := range pyVals {
		bad("Python", "%s is not in the registry", n)
	}

	// protocol.md: rows | bit | 0xVALUE | name | ...
	protoRe := regexp.MustCompile(`(?m)^\| (\d+) \| (0x[0-9A-Fa-f]+) \| ([^|]+?) \|`)
	seen := map[uint64]bool{}
	protoTable := tableAfter(src["protocol.md"], "| Bit | Value | Name | Set when |")
	if protoTable == "" {
		bad("protocol.md", "the CAPS table (header 'Bit | Value | Name | Set when') is not there")
	}
	for _, m := range protoRe.FindAllStringSubmatch(protoTable, -1) {
		b, _ := strconv.ParseUint(m[1], 10, 8)
		r, ok := byBit[uint(b)]
		if !ok {
			bad("protocol.md", "row for bit %d, which is not in the registry", b)
			continue
		}
		seen[b] = true
		if v, err := strconv.ParseUint(m[2][2:], 16, 32); err != nil || v != uint64(1)<<r.bit {
			bad("protocol.md", "bit %d value is %s, want %#x", b, m[2], uint32(1)<<r.bit)
		}
		if m[3] != r.proto {
			bad("protocol.md", "bit %d is named %q, want %q", b, m[3], r.proto)
		}
	}
	for _, r := range capRegistry {
		if !seen[uint64(r.bit)] {
			bad("protocol.md", "no row for bit %d (%s)", r.bit, r.proto)
		}
	}
	if !strings.Contains(strings.Join(strings.Fields(src["protocol.md"]), " "), "CAPS bits "+reserved) {
		bad("protocol.md", "section 13 point 6 does not say that CAPS bits %s are reserved", reserved)
	}
	for _, m := range regexp.MustCompile(`(?s)[Bb]its? (\d+)(?: and (\d+)| to (\d+))? (?:is|are) not assigned here`).FindAllStringSubmatch(src["protocol.md"]+src["api.md"], -1) {
		bad("protocol.md or api.md", "stale note %q", m[0])
	}

	// api.md: rows | bit | name | ... in the Capabilities table.
	apiRe := regexp.MustCompile(`(?m)^\| (\d+) \| ([a-z0-9][^|]*?) \| (?:always|the |` + "`" + `|-)`)
	apiSeen := map[uint64]bool{}
	apiTable := tableAfter(src["api.md"], "| Bit | Name | Set when |")
	if apiTable == "" {
		bad("api.md", "the capabilities table (header 'Bit | Name | Set when') is not there")
	}
	for _, m := range apiRe.FindAllStringSubmatch(apiTable, -1) {
		b, _ := strconv.ParseUint(m[1], 10, 8)
		r, ok := byBit[uint(b)]
		switch {
		case !ok:
			bad("api.md", "row for bit %d, which is not in the registry", b)
		case m[2] != r.api:
			bad("api.md", "bit %d is named %q, want %q", b, m[2], r.api)
		default:
			apiSeen[b] = true
		}
	}
	for _, r := range capRegistry {
		if !apiSeen[uint64(r.bit)] {
			bad("api.md", "no row for bit %d (%s)", r.bit, r.api)
		}
	}

	// sdk-guide.md: rows | `PSNR_CAP_X` | bit | ...
	sdkRe := regexp.MustCompile("(?m)^\\| `(PSNR_CAP_[A-Z0-9_]+)` \\| (\\d+) \\|")
	sdk := map[string]uint64{}
	for _, m := range sdkRe.FindAllStringSubmatch(src["sdk-guide.md"], -1) {
		sdk[m[1]], _ = strconv.ParseUint(m[2], 10, 8)
	}
	for _, r := range capRegistry {
		v, has := sdk[r.cName]
		switch {
		case !has:
			bad("sdk-guide.md", "bit %d: no row for %s", r.bit, r.cName)
		case v != uint64(r.bit):
			bad("sdk-guide.md", "%s is listed as bit %d, want %d", r.cName, v, r.bit)
		}
		delete(sdk, r.cName)
	}
	for n := range sdk {
		bad("sdk-guide.md", "%s is not in the registry", n)
	}
	if !strings.Contains(src["sdk-guide.md"], "Bits "+reserved+" are reserved") {
		bad("sdk-guide.md", "does not say that bits %s are reserved", reserved)
	}
	sort.Strings(out)
	return out
}

// tableAfter returns the lines from the header line up to the first blank line after it; "" if there is no such header.
func tableAfter(text, header string) string {
	i := strings.Index(text, header)
	if i < 0 {
		return ""
	}
	rest := text[i:]
	if j := strings.Index(rest, "\n\n"); j >= 0 {
		rest = rest[:j]
	}
	return rest
}

// shiftBit returns n for the expression `1 << n`.
func shiftBit(e ast.Expr) (uint64, bool) {
	b, ok := e.(*ast.BinaryExpr)
	if !ok || b.Op != token.SHL {
		return 0, false
	}
	one, ok1 := b.X.(*ast.BasicLit)
	n, ok2 := b.Y.(*ast.BasicLit)
	if !ok1 || !ok2 || one.Value != "1" {
		return 0, false
	}
	v, err := strconv.ParseUint(n.Value, 10, 8)
	return v, err == nil
}

func readCapSources(t *testing.T) map[string]string {
	t.Helper()
	src := map[string]string{}
	for name, p := range capSourcePaths {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		src[name] = string(b)
	}
	return src
}

func TestCapsRegistry(t *testing.T) {
	for _, p := range capRegistryProblems(readCapSources(t)) {
		t.Error(p)
	}
}

// Each source gets one planted fault, and the registry test must report it for that source. A fault that goes
// unreported means the check for that source reads nothing.
func TestCapsRegistryDetectsFaults(t *testing.T) {
	good := readCapSources(t)
	if p := capRegistryProblems(good); len(p) != 0 {
		t.Fatalf("the real sources are not clean, so a control proves nothing: %v", p)
	}
	faults := []struct {
		source, from, to string
	}{
		{"go client", "CapUsersRoom    = 1 << 14", "CapUsersRoom    = 1 << 13"},
		{"go client", "CapInvites      = 1 << 11", "CapInvitesX     = 1 << 11"},
		{"go client", "CapRelay        = 1 << 5 ", "CapRelay        = 1 << 5 \n\tCapNew = 1 << 15 "},
		{"C header", "PSNR_CAP_SEARCH_FILTER = 1u << 12", "PSNR_CAP_SEARCH_FILTER = 1u << 11"},
		{"C header", "PSNR_CAP_USERS_ROOM = 1u << 14", "PSNR_CAP_USERS_ROOM = 1u << 14,\n    PSNR_CAP_EXTRA = 1u << 15"},
		{"Python", "CAP_INVITES, CAP_SEARCH_FILTER, CAP_SCORE_LATEST, CAP_USERS_ROOM = 1 << 11, 1 << 12, 1 << 13, 1 << 14", "CAP_INVITES, CAP_SEARCH_FILTER, CAP_SCORE_LATEST, CAP_USERS_ROOM = 1 << 11, 1 << 12, 1 << 14, 1 << 13"},
		{"protocol.md", "| 12 | 0x1000 | search filter |", "| 12 | 0x2000 | search filter |"},
		{"protocol.md", "| 13 | 0x2000 | latest score |", "| 13 | 0x2000 | newest score |"},
		{"protocol.md", "CAPS bits 15 and", "CAPS bits 11 and"},
		{"protocol.md", "| 14 | 0x4000 | users with room |", "| 15 | 0x4000 | users with room |"},
		{"protocol.md", "| Bit | Value | Name | Set when |", "| Bit | Value | Name | Set |"},
		{"api.md", "| 11 | invites | always", "| 10 | invites | always"},
		{"api.md", "SEARCH_ROOMS takes a flags mask and value (see below) |", "SEARCH_ROOMS takes a flags mask and value (see below). Bit 11 is not assigned here. |"},
		{"api.md", "| 14 | users with room | always", "| 14 | users | always"},
		{"sdk-guide.md", "| `PSNR_CAP_SCORE_LATEST` | 13 |", "| `PSNR_CAP_SCORE_LATEST` | 12 |"},
		{"sdk-guide.md", "Bits 15 and up are reserved", "Bits 11 and up are reserved"},
	}
	for _, f := range faults {
		if !strings.Contains(good[f.source], f.from) {
			t.Errorf("%s: the control's text %q is not in the file; update the control", f.source, f.from)
			continue
		}
		bad := map[string]string{}
		for k, v := range good {
			bad[k] = v
		}
		bad[f.source] = strings.Replace(good[f.source], f.from, f.to, 1)
		got := capRegistryProblems(bad)
		found := false
		for _, p := range got {
			if strings.HasPrefix(p, f.source+":") || (f.source == "protocol.md" || f.source == "api.md") && strings.HasPrefix(p, "protocol.md or api.md:") {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: planted %q -> %q, and the registry test reported %v", f.source, f.from, f.to, got)
		}
	}
	// The server's own constants are in the table: one wrong value must be reported.
	saved := capRegistry[12].server
	capRegistry[12].server = 1 << 11
	got := capRegistryProblems(good)
	capRegistry[12].server = saved
	if len(got) == 0 || !strings.HasPrefix(got[0], "server:") {
		t.Errorf("a wrong server constant was reported as %v", got)
	}
}
