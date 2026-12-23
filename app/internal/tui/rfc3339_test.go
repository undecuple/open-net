package tui

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/undecuple/open-net/app/framework"
)

// rfc3339UTC is the date-time of RFC 3339 section 5.6 with the "Z" offset and no fraction, the form Go's time.RFC3339
// layout writes for a UTC time with whole seconds.
var rfc3339UTC = regexp.MustCompile(`^\d{4}-(0[1-9]|1[0-2])-(0[1-9]|[12]\d|3[01])T([01]\d|2[0-3]):[0-5]\d:([0-5]\d|60)Z$`)

// TestCachedSnapshotTimeIsRFC3339 checks the one timestamp the terminal UI shows as RFC 3339 that a test can reach without
// a running server: the time of a cached friends snapshot (profile.go). The hosted server's start time (host.go) uses the
// same layout; TestHostStartAndStop checks it. See docs/standards.md.
func TestCachedSnapshotTimeIsRFC3339(t *testing.T) {
	at := time.Date(2026, 3, 4, 5, 6, 7, 800_000_000, time.UTC)
	m := New(Options{SocialOrigin: "https://relay.example.invalid"})
	m.profileView = &framework.View{AccountID: "synthetic", Relays: []framework.RelayView{{Origin: "https://relay.example.invalid", FetchedAt: at.UnixMilli()}}}
	m.menu = paneFriends
	const label = "Cached authenticated snapshot: "
	for _, line := range m.profileLines() {
		if stamp, ok := strings.CutPrefix(line, label); ok {
			if !rfc3339UTC.MatchString(stamp) {
				t.Fatalf("%q is not an RFC 3339 date-time in UTC", stamp)
			}
			if got, err := time.Parse(time.RFC3339, stamp); err != nil || !got.Equal(at.Truncate(time.Second)) {
				t.Fatalf("%q reads back as %v (%v), want %v", stamp, got, err, at.Truncate(time.Second))
			}
			return
		}
	}
	t.Fatalf("no line starts with %q", label)
}
