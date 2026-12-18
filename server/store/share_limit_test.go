package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// shareLimits are small limits for the share tests: a store of 100 entries.
func shareLimits() Limits {
	return Limits{Titles: 50, BoardsPerTitle: 100, EntriesPerBoard: 100, Entries: 100,
		EntriesPerTitle: 50, EntriesPerName: 20, NewPerSource: 30, TitlesPerSource: 4}
}

func put(t *testing.T, s Store, title string, board uint32, who, src string) error {
	t.Helper()
	_, err := s.Put(context.Background(), Key{title, board}, false, Entry{OnlineID: who, Score: 1, At: at(0), Source: src})
	return err
}

// One title holds at most its share; the other titles keep their room.
func TestShareTitleLimit(t *testing.T) {
	m := NewMemoryWith(shareLimits())
	for i := 0; i < 50; i++ {
		if err := put(t, m, "T", uint32(i), fmt.Sprint(i%10), ""); err != nil {
			t.Fatalf("entry %d: %v", i, err)
		}
	}
	if err := put(t, m, "T", 99, "x", ""); !errors.Is(err, ErrFull) || !strings.Contains(err.Error(), "entries of the title") {
		t.Fatalf("entry 51 of one title: %v, want ErrFull for the title's entries", err)
	}
	if err := put(t, m, "U", 1, "x", ""); err != nil {
		t.Fatalf("another title after one reached its share: %v", err)
	}
	if rank, err := m.Put(context.Background(), Key{"T", 0}, false, Entry{OnlineID: "0", Score: 5, At: at(1)}); err != nil || rank != 1 {
		t.Fatalf("a kept player improving at the share: rank %d err %v", rank, err)
	}
}

// One name holds at most EntriesPerName entries, across titles.
func TestShareNameLimit(t *testing.T) {
	m := NewMemoryWith(shareLimits())
	for i := 0; i < 20; i++ {
		if err := put(t, m, fmt.Sprint("T", i%3), uint32(i), "one", ""); err != nil {
			t.Fatalf("entry %d: %v", i, err)
		}
	}
	if err := put(t, m, "T9", 1, "one", ""); !errors.Is(err, ErrFull) || !strings.Contains(err.Error(), "entries of the name") {
		t.Fatalf("entry 21 of one name: %v, want ErrFull for the name", err)
	}
	if err := put(t, m, "T9", 1, "two", ""); err != nil {
		t.Fatalf("another name: %v", err)
	}
}

// One source adds at most NewPerSource entries and starts at most TitlesPerSource titles; entries with no source, and
// other sources, are not held back by it.
func TestShareSourceLimits(t *testing.T) {
	m := NewMemoryWith(shareLimits())
	for i := 0; i < 30; i++ {
		if err := put(t, m, "T", uint32(i), fmt.Sprint("n", i), "a"); err != nil {
			t.Fatalf("entry %d: %v", i, err)
		}
	}
	if err := put(t, m, "T", 40, "late", "a"); !errors.Is(err, ErrFull) || !strings.Contains(err.Error(), "entries from the source") {
		t.Fatalf("entry 31 from one source: %v, want ErrFull for the source", err)
	}
	for _, src := range []string{"b", ""} {
		if err := put(t, m, "T", 40, "late"+src, src); err != nil {
			t.Fatalf("source %q after a full one: %v", src, err)
		}
	}
	// an update of an entry the full source added is not refused, and stays counted against that source
	if rank, err := m.Put(context.Background(), Key{"T", 0}, false, Entry{OnlineID: "n0", Score: 9, At: at(2), Source: "c"}); err != nil || rank != 1 {
		t.Fatalf("update from a full source: rank %d err %v", rank, err)
	}
	if n := m.(*memory).sources["c"]; n != 0 {
		t.Fatalf("an update moved the entry to source c: %d", n)
	}
	if _, err := m.Clear(context.Background(), "T", "n0"); err != nil {
		t.Fatal(err)
	}
	if a, c := m.(*memory).sources["a"], m.(*memory).sources["c"]; a != 29 || c != 0 {
		t.Fatalf("after clearing the updated entry: source a holds %d, c %d; want 29 and 0", a, c)
	}

	m = NewMemoryWith(shareLimits())
	for i := 0; i < 4; i++ {
		if err := put(t, m, fmt.Sprint("T", i), 1, "p", "a"); err != nil {
			t.Fatalf("title %d: %v", i, err)
		}
	}
	if err := put(t, m, "T4", 1, "p", "a"); !errors.Is(err, ErrFull) || !strings.Contains(err.Error(), "titles from the source") {
		t.Fatalf("title 5 from one source: %v, want ErrFull for the source's titles", err)
	}
	if err := put(t, m, "T0", 2, "p", "a"); err != nil {
		t.Fatalf("a new board of a title the source started: %v", err)
	}
	if err := put(t, m, "T4", 1, "p", "b"); err != nil {
		t.Fatalf("the same title from another source: %v", err)
	}
}

// Range, Lookup and Boards never return an entry's source.
func TestShareSourceNotReturned(t *testing.T) {
	m := NewMemoryWith(shareLimits())
	if err := put(t, m, "T", 1, "p", "192.0.2.1"); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	_, rows, _ := m.Range(ctx, Key{"T", 1}, 0, 10)
	_, byID, _, _ := m.Lookup(ctx, Key{"T", 1}, []string{"p"})
	boards, _ := m.Boards(ctx)
	if rows[0].Source != "" || byID[0].Source != "" || boards[0].Leader.Source != "" {
		t.Fatalf("source returned: %q %q %q", rows[0].Source, byID[0].Source, boards[0].Leader.Source)
	}
}

// Clear removes a title, a name, or a name in one title; boards left empty go, and the freed room counts again.
func TestShareClear(t *testing.T) {
	ctx := context.Background()
	m := NewMemoryWith(shareLimits()).(*memory)
	for i := 0; i < 30; i++ {
		if err := put(t, m, fmt.Sprint("T", i%3), uint32(i%5), fmt.Sprint("n", i%7), "a"); err != nil {
			t.Fatalf("entry %d: %v", i, err)
		}
	}
	if err := put(t, m, "T0", 9, "x", "a"); !errors.Is(err, ErrFull) {
		t.Fatalf("source not full before the clear: %v", err)
	}
	if n, _ := m.Clear(ctx, "", ""); n != 0 {
		t.Fatalf("an empty clear removed %d", n)
	}
	n, err := m.Clear(ctx, "T1", "")
	if err != nil || n != 10 || m.titles["T1"] != 0 || m.titleEntries["T1"] != 0 || m.entries != 20 {
		t.Fatalf("clear title: removed %d err %v; boards %d entries %d of %d", n, err, m.titles["T1"], m.titleEntries["T1"], m.entries)
	}
	if err := put(t, m, "T0", 9, "x", "a"); err != nil {
		t.Fatalf("the source after its entries were cleared: %v", err)
	}
	n, err = m.Clear(ctx, "T0", "n0")
	if err != nil || n == 0 {
		t.Fatalf("clear a name in a title: removed %d err %v", n, err)
	}
	if _, _, ranks, _ := m.Lookup(ctx, Key{"T0", 0}, []string{"n0"}); ranks[0] != 0 {
		t.Fatalf("n0 still ranked on T0 board 0")
	}
	before := m.names["n3"]
	n, err = m.Clear(ctx, "", "n3")
	if err != nil || n != before || m.names["n3"] != 0 {
		t.Fatalf("clear a name everywhere: removed %d of %d err %v", n, before, err)
	}
	total := 0
	for k, b := range m.boards {
		if len(b.entries) == 0 || len(b.order) != len(b.entries) {
			t.Fatalf("board %v: %d entries, %d in order", k, len(b.entries), len(b.order))
		}
		total += len(b.entries)
	}
	if total != m.entries {
		t.Fatalf("count %d, boards hold %d", m.entries, total)
	}
	n, _ = m.Clear(ctx, "T0", "")
	n2, _ := m.Clear(ctx, "T2", "")
	if n+n2+0 == 0 || len(m.boards) != 0 || m.entries != 0 || len(m.names) != 0 || len(m.sources) != 0 || len(m.sourceTitles) != 0 || len(m.titleSource) != 0 {
		t.Fatalf("after clearing every title: %d boards, %d entries, maps %v %v %v %v", len(m.boards), m.entries, m.names, m.sources, m.sourceTitles, m.titleSource)
	}
}

// A clear is saved: the reopened file has neither the cleared entries nor any source.
func TestShareClearFileSaved(t *testing.T) {
	dir := t.TempDir()
	os.Chmod(dir, 0o700)
	path := filepath.Join(dir, "scores.json")
	f, err := OpenFileWith(path, shareLimits())
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 6; i++ {
		if err := put(t, f, fmt.Sprint("T", i%2), 1, fmt.Sprint("p", i), "198.51.100.7"); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := f.Clear(context.Background(), "T1", ""); err != nil || n != 3 {
		t.Fatalf("clear: %d %v", n, err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "198.51.100.7") || strings.Contains(string(b), `"T1"`) {
		t.Fatalf("file holds a source or the cleared title: %s", b)
	}
	var doc fileDoc
	if err := json.Unmarshal(b, &doc); err != nil || len(doc.Boards) != 1 || len(doc.Boards[0].Entries) != 3 {
		t.Fatalf("file: %v %+v", err, doc)
	}
	g, err := OpenFileWith(path, shareLimits())
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	if total, _, _ := g.Range(context.Background(), Key{"T0", 1}, 0, 10); total != 3 {
		t.Fatalf("reopened: %d entries, want 3", total)
	}
}

// A file whose title holds more than the title share (written by an older server, or with other limits) still loads;
// new entries for that title are refused until it is below the share again.
func TestShareFileOverShareLoads(t *testing.T) {
	dir := t.TempDir()
	os.Chmod(dir, 0o700)
	path := filepath.Join(dir, "scores.json")
	f, err := OpenFileWith(path, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 60; i++ {
		if err := put(t, f, "T", uint32(i), "p", ""); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	g, err := OpenFileWith(path, shareLimits())
	if err != nil {
		t.Fatalf("a file over the title share: %v", err)
	}
	defer g.Close()
	if err := put(t, g, "T", 99, "q", ""); !errors.Is(err, ErrFull) {
		t.Fatalf("new entry of a title over its share: %v", err)
	}
}
