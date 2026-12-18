// Package store keeps the server's leaderboards behind one interface, so the
// backend can change without touching the protocol handlers. Two backends
// exist: memory, and file, which is memory with the boards kept in a JSON
// file between runs. The -db setting that picks a backend is parsed by Open.
//
// The rules every backend keeps (and storetest checks): one board per Key;
// each player's best score stands; a board's order is fixed by the first Put
// to it; ties are broken by who got there first (the earlier At ranks
// higher); ranks are 1-based.
package store

import (
	"context"
	"errors"
	"strings"
	"time"
)

// Key names one board: a title (its NP communication ID) and the board id
// the title uses.
type Key struct {
	Title string
	Board uint32
}

// Entry is one player's score on a board. Comment is at most 64 bytes (the
// handlers check that); callers must not change it after a Put or a read.
type Entry struct {
	OnlineID string
	Score    int64
	Comment  []byte
	At       time.Time

	// Source says where a new entry came from (the server passes the
	// client's address, an IPv6 one cut to its /64), for the per-source
	// limits. It is kept in memory only: never written to the score file and
	// never returned by Range, Lookup or Boards. Empty: no per-source limit.
	Source string
}

// Board is the summary the status page shows.
type Board struct {
	Key     Key
	Entries int
	Leader  Entry // the rank 1 entry; zero when Entries is 0
}

// Store holds the boards. It is safe for concurrent use. Every call takes a
// context, and an error means the request failed: the server answers it with
// an ERROR and carries on. Errors must never hold the connection string.
type Store interface {
	// Put records e on board k, keeping the player's best: a worse score
	// leaves the old entry (and its At) in place. ascending (lower is better)
	// applies only when the Put creates the board. It returns the player's
	// rank after the Put. A backend with a limit on titles, boards or players
	// refuses a new title, board or player past it with ErrFull; a player already on the board is
	// never refused for a limit.
	Put(ctx context.Context, k Key, ascending bool, e Entry) (rank uint32, err error)

	// PutLatest is Put for a board that keeps each player's latest score, not
	// their best: the new entry replaces the player's old one whether it is
	// better or worse, and its At is the new time (so the tie-break is who
	// reached the score last). Everything else is as for Put: ascending
	// applies only when the call creates the board, the limits and ErrFull
	// are the same, and the return is the player's rank after the call. A
	// board may be written with Put and PutLatest alike; each call applies its
	// own rule to the player's one entry.
	PutLatest(ctx context.Context, k Key, ascending bool, e Entry) (rank uint32, err error)

	// Range returns the board's entry count and up to count entries in rank
	// order, starting offset entries from the top (offset 0 is rank 1). An
	// offset past the end gives no rows. A missing board has total 0.
	Range(ctx context.Context, k Key, offset, count int) (total int, rows []Entry, err error)

	// Lookup returns the board's entry count and, for each of ids (repeats
	// allowed), that player's entry and rank. Rank 0 means no score; its
	// entry is then the zero Entry. Names match exactly.
	Lookup(ctx context.Context, k Key, ids []string) (total int, rows []Entry, ranks []uint32, err error)

	// Clear removes scores. With title and onlineID both set it removes that
	// player's entries on the title's boards; with only title, every board of
	// the title; with only onlineID, that player's entries on every board of
	// every title. Names match exactly, as in Lookup. A board left with no
	// entries is removed. It returns the number of entries removed; both
	// empty removes nothing. The freed room counts again for every limit.
	Clear(ctx context.Context, title, onlineID string) (removed int, err error)

	// Boards lists every board with its entry count and leader, in no
	// particular order.
	Boards(ctx context.Context) ([]Board, error)

	// Name is the backend's name, for the log ("memory" or "file").
	Name() string

	// Close releases the store; the file backend writes its boards a last
	// time. It is called once, on a clean stop.
	Close() error
}

// ErrFull is what Put returns when a limit would be passed (the error wraps
// it and names the limit). The score is not recorded.
var ErrFull = errors.New("score store is full: a title, board or player limit is reached")

// ErrUnknown is the error for a -db setting that names no backend. It holds
// none of the setting's text.
var ErrUnknown = errors.New("not a known storage setting (this version takes off, memory or file:PATH)")

// NotBuiltError is the error for a -db setting that names a backend this
// version does not have. Backend is the scheme only, never what follows it.
type NotBuiltError struct{ Backend string }

func (e *NotBuiltError) Error() string {
	return "the " + e.Backend + " backend is not built yet; this version takes off, memory or file:PATH"
}

// planned are the schemes Open recognises but cannot open yet. Only the
// name from this table goes into an error, never the setting itself.
var planned = []struct{ prefix, name string }{
	{"sqlite:", "sqlite"},
	{"postgres://", "postgres"},
	{"postgresql://", "postgresql"},
	{"mysql://", "mysql"},
}

// Open is OpenWith with the default limits.
func Open(setting string) (Store, error) { return OpenWith(setting, DefaultLimits()) }

// OpenWith returns the backend a -db setting names: off (the default) and
// memory both give the memory backend, and file:PATH the file backend on
// that absolute path (OpenFileWith), with the limits l. The setting may be a connection string with
// a password in it, so no error Open returns contains any of it; the file
// backend's errors name its path, which is no secret.
func OpenWith(setting string, l Limits) (Store, error) {
	raw := strings.TrimSpace(setting)
	s := strings.ToLower(raw)
	switch s {
	case "off", "memory":
		return NewMemoryWith(l), nil
	}
	if strings.HasPrefix(s, "file:") {
		return OpenFileWith(raw[len("file:"):], l)
	}
	for _, p := range planned {
		if strings.HasPrefix(s, p.prefix) {
			return nil, &NotBuiltError{Backend: p.name}
		}
	}
	return nil, ErrUnknown
}
