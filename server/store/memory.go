package store

import (
	"context"
	"fmt"
	"math"
	"sort"
	"sync"
)

// The memory backend's default limits: a Put that would go past one returns ErrFull.
// An update of a player already on the board is never refused.
const (
	maxTitles          = 1000   // titles that may have boards
	maxBoardsPerTitle  = 1000   // boards one title may have
	maxEntriesPerBoard = 10000  // players on one board
	maxEntriesInAll    = 100000 // players across all boards, as many as the file backend keeps

	// The share limits keep one title, one name or one source from taking the whole store.
	maxEntriesPerTitle = maxEntriesInAll / 2 // entries across one title's boards
	maxEntriesPerName  = 2000                // entries one online ID holds, across every title
	maxNewPerSource    = 5000                // new entries one source (Entry.Source) adds in this run
	maxTitlesPerSource = 64                  // titles one source starts in this run (the first score of a title)
)

// Limits are a backend's limits. Each new entry is checked against them; a
// player already on a board is never refused. Zero in a field means no limit.
type Limits struct {
	Titles          int // titles that may have boards
	BoardsPerTitle  int // boards one title may have
	EntriesPerBoard int // players on one board
	Entries         int // players across all boards (the file backend never keeps more than 100000)
	EntriesPerTitle int // entries across one title's boards
	EntriesPerName  int // entries one online ID holds across every board of every title
	NewPerSource    int // entries one source adds that the store still holds; entries from a score file have no source
	TitlesPerSource int // titles one source started that the store still holds
}

// DefaultLimits are the limits NewMemory, Open and OpenFile use.
func DefaultLimits() Limits {
	return Limits{
		Titles:          maxTitles,
		BoardsPerTitle:  maxBoardsPerTitle,
		EntriesPerBoard: maxEntriesPerBoard,
		Entries:         maxEntriesInAll,
		EntriesPerTitle: maxEntriesPerTitle,
		EntriesPerName:  maxEntriesPerName,
		NewPerSource:    maxNewPerSource,
		TitlesPerSource: maxTitlesPerSource,
	}
}

// memory keeps the boards in maps, behind one lock. Everything goes with the
// process: a restart empties every board.
type memory struct {
	mu     sync.Mutex
	boards map[Key]*board
	titles map[string]int // boards per title

	entries      int               // players across all boards
	titleEntries map[string]int    // entries per title
	names        map[string]int    // entries per online ID, across every title
	sources      map[string]int    // entries held per source (Entry.Source), for those that have one
	titleSource  map[string]string // the source that started each title, for titles started with one
	sourceTitles map[string]int    // titles held per source that started them
	changes      uint64            // counts the Puts that changed a board, for the file backend

	// The limits are fields so tests can lower them; newMemory sets them from Limits.
	maxTitles          int
	maxBoardsPerTitle  int
	maxEntriesPerBoard int
	maxEntries         int // players across all boards; 0 for no limit
	maxEntriesPerTitle int // 0 for no limit, as for the three below
	maxEntriesPerName  int
	maxNewPerSource    int
	maxTitlesPerSource int
}

type board struct {
	ascending bool // lower is better (lap times)
	entries   map[string]*Entry
	order     []*Entry // every entry, best first; equal entries stay in the order they were added
}

// NewMemory returns an empty memory backend with the default limits.
func NewMemory() Store { return newMemory(DefaultLimits()) }

// NewMemoryWith returns an empty memory backend with the limits l.
func NewMemoryWith(l Limits) Store { return newMemory(l) }

func newMemory(l Limits) *memory {
	unlimited := func(n int) int {
		if n <= 0 {
			return math.MaxInt
		}
		return n
	}
	return &memory{
		boards:             map[Key]*board{},
		titles:             map[string]int{},
		titleEntries:       map[string]int{},
		names:              map[string]int{},
		sources:            map[string]int{},
		titleSource:        map[string]string{},
		sourceTitles:       map[string]int{},
		maxTitles:          unlimited(l.Titles),
		maxBoardsPerTitle:  unlimited(l.BoardsPerTitle),
		maxEntriesPerBoard: unlimited(l.EntriesPerBoard),
		maxEntries:         max(l.Entries, 0),
		maxEntriesPerTitle: max(l.EntriesPerTitle, 0),
		maxEntriesPerName:  max(l.EntriesPerName, 0),
		maxNewPerSource:    max(l.NewPerSource, 0),
		maxTitlesPerSource: max(l.TitlesPerSource, 0),
	}
}

// better reports whether a ranks above c on this board: the score first, then
// the earlier At.
func (b *board) better(a, c *Entry) bool {
	if a.Score != c.Score {
		if b.ascending {
			return a.Score < c.Score
		}
		return a.Score > c.Score
	}
	return a.At.Before(c.At)
}

// insertAt is where e goes in order: after every entry that ranks at or above
// it, so an exact tie ranks below the one that was added first.
func (b *board) insertAt(e *Entry) int {
	return sort.Search(len(b.order), func(i int) bool { return b.better(e, b.order[i]) })
}

// indexOf is the position of e in order, or -1 if e is not on the board. The
// entries above e form a prefix of order, so the search lands at the start of
// e's group of equal entries; that group is scanned for e itself.
func (b *board) indexOf(e *Entry) int {
	i := sort.Search(len(b.order), func(i int) bool { return !b.better(b.order[i], e) })
	for ; i < len(b.order); i++ {
		if b.order[i] == e {
			return i
		}
	}
	return -1
}

// add puts e on the board as its player's entry. The caller has removed any
// previous entry for that player.
func (b *board) add(e *Entry) {
	i := b.insertAt(e)
	b.order = append(b.order, nil)
	copy(b.order[i+1:], b.order[i:])
	b.order[i] = e
	b.entries[e.OnlineID] = e
}

// remove takes e out of order; the caller replaces it in entries.
func (b *board) remove(e *Entry) {
	if i := b.indexOf(e); i >= 0 {
		b.order = append(b.order[:i], b.order[i+1:]...)
	}
}

// rankOf is the 1-based rank of the player's entry, 0 when they have none.
func (b *board) rankOf(onlineID string) uint32 {
	e := b.entries[onlineID]
	if e == nil {
		return 0
	}
	if i := b.indexOf(e); i >= 0 {
		return uint32(i + 1)
	}
	return 0
}

func (m *memory) Put(ctx context.Context, k Key, ascending bool, e Entry) (uint32, error) {
	return m.put(ctx, k, ascending, false, e)
}

func (m *memory) PutLatest(ctx context.Context, k Key, ascending bool, e Entry) (uint32, error) {
	return m.put(ctx, k, ascending, true, e)
}

// full reports which limit a new entry e on board k would pass, or "" when it passes none. The caller holds m.mu and
// has checked that e's player is not on the board yet; b is the board, nil when the Put would create it.
func (m *memory) full(k Key, b *board, e *Entry) string {
	over := func(n, limit int) bool { return limit > 0 && n >= limit }
	n := 0
	if b != nil {
		n = len(b.entries)
	}
	newTitle := b == nil && m.titles[k.Title] == 0
	switch {
	case n >= m.maxEntriesPerBoard:
		return "players on the board"
	case over(m.entries, m.maxEntries):
		return "players in all"
	case b == nil && m.titles[k.Title] >= m.maxBoardsPerTitle:
		return "boards of the title"
	case newTitle && len(m.titles) >= m.maxTitles:
		return "titles" // a new title, and the store already has the most it keeps
	case over(m.titleEntries[k.Title], m.maxEntriesPerTitle):
		return "entries of the title"
	case over(m.names[e.OnlineID], m.maxEntriesPerName):
		return "entries of the name"
	case e.Source != "" && over(m.sources[e.Source], m.maxNewPerSource):
		return "entries from the source"
	case e.Source != "" && newTitle && over(m.sourceTitles[e.Source], m.maxTitlesPerSource):
		return "titles from the source"
	}
	return ""
}

// put records e: the player's best when latest is false, their latest when true.
func (m *memory) put(ctx context.Context, k Key, ascending, latest bool, e Entry) (uint32, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	b := m.boards[k]
	var old *Entry
	if b != nil {
		old = b.entries[e.OnlineID]
	}
	if old == nil {
		if why := m.full(k, b, &e); why != "" {
			return 0, fmt.Errorf("%w (%s)", ErrFull, why)
		}
	} else {
		e.Source = old.Source // the entry stays counted where it was first counted
	}
	if b == nil {
		if m.titles[k.Title] == 0 && e.Source != "" {
			m.titleSource[k.Title] = e.Source
			m.sourceTitles[e.Source]++
		}
		b = &board{ascending: ascending, entries: map[string]*Entry{}}
		m.boards[k] = b
		m.titles[k.Title]++
	}
	e.Comment = append([]byte(nil), e.Comment...)
	if old == nil {
		b.add(&e)
		m.count(k.Title, &e, 1)
		m.changes++
	} else if latest || b.better(&e, old) {
		b.remove(old)
		b.add(&e)
		m.changes++
	}
	return b.rankOf(e.OnlineID), nil
}

// count adds d (1 or -1) to the counts e is in. The caller holds m.mu.
func (m *memory) count(title string, e *Entry, d int) {
	m.entries += d
	add := func(c map[string]int, key string) {
		if c[key] += d; c[key] <= 0 {
			delete(c, key)
		}
	}
	add(m.titleEntries, title)
	add(m.names, e.OnlineID)
	if e.Source != "" {
		add(m.sources, e.Source)
	}
}

// Clear removes entries: see Store. The caller's names match exactly, as in Lookup.
func (m *memory) Clear(ctx context.Context, title, onlineID string) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if title == "" && onlineID == "" {
		return 0, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	removed := 0
	for k, b := range m.boards {
		if title != "" && k.Title != title {
			continue
		}
		if onlineID == "" {
			for _, e := range b.order {
				m.count(k.Title, e, -1)
			}
			removed += len(b.order)
			b.order, b.entries = nil, map[string]*Entry{}
		} else if e := b.entries[onlineID]; e != nil {
			b.remove(e)
			delete(b.entries, onlineID)
			m.count(k.Title, e, -1)
			removed++
		}
		if len(b.entries) == 0 { // a board is never kept empty: the score file has none
			delete(m.boards, k)
			if m.titles[k.Title]--; m.titles[k.Title] <= 0 {
				delete(m.titles, k.Title)
				if src, ok := m.titleSource[k.Title]; ok {
					delete(m.titleSource, k.Title)
					if m.sourceTitles[src]--; m.sourceTitles[src] <= 0 {
						delete(m.sourceTitles, src)
					}
				}
			}
		}
	}
	if removed > 0 {
		m.changes++
	}
	return removed, nil
}

// public is the entry as a caller may see it: without its source.
func public(e *Entry) Entry {
	c := *e
	c.Source = ""
	return c
}

func (m *memory) Range(ctx context.Context, k Key, offset, count int) (int, []Entry, error) {
	if err := ctx.Err(); err != nil {
		return 0, nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var order []*Entry
	if b := m.boards[k]; b != nil {
		order = b.order
	}
	total := len(order)
	lo := min(max(offset, 0), total)
	hi := min(lo+max(count, 0), total)
	rows := make([]Entry, 0, hi-lo)
	for _, e := range order[lo:hi] {
		rows = append(rows, public(e))
	}
	return total, rows, nil
}

func (m *memory) Lookup(ctx context.Context, k Key, ids []string) (int, []Entry, []uint32, error) {
	if err := ctx.Err(); err != nil {
		return 0, nil, nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	rows := make([]Entry, len(ids))
	ranks := make([]uint32, len(ids))
	b := m.boards[k]
	if b == nil {
		return 0, rows, ranks, nil
	}
	for i, who := range ids {
		if e := b.entries[who]; e != nil {
			rows[i], ranks[i] = public(e), b.rankOf(who)
		}
	}
	return len(b.order), rows, ranks, nil
}

func (m *memory) Boards(ctx context.Context) ([]Board, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Board, 0, len(m.boards))
	for k, b := range m.boards {
		bi := Board{Key: k, Entries: len(b.order)}
		if len(b.order) > 0 {
			bi.Leader = public(b.order[0])
		}
		out = append(out, bi)
	}
	return out, nil
}

func (m *memory) Name() string { return "memory" }

func (m *memory) Close() error { return nil }
