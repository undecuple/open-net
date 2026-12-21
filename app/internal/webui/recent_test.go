package webui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/undecuple/open-net/app/internal/config"
	"github.com/undecuple/open-net/app/internal/games"
	"github.com/undecuple/open-net/app/internal/servers"
)

func recentState(t *testing.T, f fixture) Recent {
	t.Helper()
	var st State
	if err := json.Unmarshal(callUI(t, f, f.token, "/api/state", nil, 200), &st); err != nil {
		t.Fatal(err)
	}
	return st.Recent
}

// clock makes the recent store's times 1000, 2000, 3000, ... so their order is certain.
func clock(f fixture) {
	n := int64(0)
	f.server.recent.now = func() time.Time { n += 1000; return time.UnixMilli(n) }
}

func readRecentFile(t *testing.T, f fixture) recentFormat {
	t.Helper()
	fh, err := os.Open(recentPathFor(f.server.opts.ConfigPath))
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	r, err := parseRecent(fh)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// Adding a game or a server, and opening a saved one's page, record a time in recent.json beside the settings file. Only
// saved items are recorded, and the other files keep their bytes: an older app reads them as before and never reads this.
func TestRecentRecordsAddsAndOpensOfSavedItemsOnly(t *testing.T) {
	f := serveUI(t)
	saveRole(t, f, "play", nil)
	clock(f)
	addServer(t, f, "Friends", "play.example.org:36100", "", 200)
	addGame(t, f, "One", "play.example.org:36100", "", "", 200)
	addGame(t, f, "Two", "play.example.org:36100", "", "", 200)
	got := recentState(t, f)
	if got.Games["One"] != 2000 || got.Games["Two"] != 3000 || len(got.Servers) != 1 || got.Servers[0].At != 1000 || got.Servers[0].Server != "play.example.org:36100" {
		t.Fatalf("after adding: %+v", got)
	}
	dir := filepath.Dir(f.server.opts.ConfigPath)
	before := map[string][]byte{}
	for _, name := range []string{config.FileName, games.FileName, servers.FileName} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		before[name] = b
	}
	callUI(t, f, f.token, "/api/recent", map[string]string{"game": "One"}, 200)
	callUI(t, f, f.token, "/api/recent", map[string]string{"server": "PLAY.example.org:36100", "status_url": ""}, 200)
	got = recentState(t, f)
	if got.Games["One"] != 4000 || got.Games["Two"] != 3000 || got.Servers[0].At != 5000 {
		t.Fatalf("after opening: %+v", got)
	}
	for _, bad := range []map[string]any{
		{"game": "Missing"}, {"server": "other.example.org:1", "status_url": ""}, {"server": "play.example.org:36100"},
		{"game": "One", "server": "play.example.org:36100", "status_url": ""}, {}, {"game": "One", "extra": 1},
	} {
		callUI(t, f, f.token, "/api/recent", bad, 400)
	}
	if again := recentState(t, f); again.Games["One"] != 4000 || len(again.Games) != 2 || len(again.Servers) != 1 {
		t.Fatalf("a refused request changed the record: %+v", again)
	}
	for name, b := range before {
		if now, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(now) != string(b) {
			t.Errorf("%s changed when a page was opened", name)
		}
	}
	file := readRecentFile(t, f)
	if len(file.Games) != 2 || len(file.Servers) != 1 {
		t.Fatalf("recent.json: %+v", file)
	}
	if runtime.GOOS != "windows" {
		if fi, err := os.Stat(recentPathFor(f.server.opts.ConfigPath)); err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("recent.json: %v %v; want mode 0600", fi, err)
		}
	}
	// Kept across a restart of the app.
	if again := newRecentStore(f.server.opts.ConfigPath).view(); again.Games["One"] != 4000 || again.Servers[0].At != 5000 {
		t.Fatalf("not persisted: %+v", again)
	}
	// A Host-only workspace has no game or server pages to open.
	saveRole(t, f, "host", nil)
	callUI(t, f, f.token, "/api/recent", map[string]string{"game": "One"}, 403)
}

// Opening a page is not an action: it is answered while another action holds the one-action lock, and it never makes
// that action, or the next one, fail.
func TestRecentDoesNotWaitForTheActionLock(t *testing.T) {
	f := serveUI(t)
	saveRole(t, f, "play", nil)
	addServer(t, f, "Friends", "play.example.org:36100", "", 200)
	f.server.action <- struct{}{}
	callUI(t, f, f.token, "/api/recent", map[string]string{"server": "play.example.org:36100", "status_url": ""}, 200)
	callUI(t, f, f.token, "/api/servers/add", map[string]string{"name": "Other", "server": "other.example.org:1", "status_url": ""}, 409)
	<-f.server.action
	addServer(t, f, "Other", "other.example.org:1", "", 200)
}

// A removed game or server leaves the file at the next write; a renamed game is recorded under its new name.
func TestRecentKeepsOnlySavedItems(t *testing.T) {
	f := serveUI(t)
	saveRole(t, f, "play", nil)
	clock(f)
	addServer(t, f, "Friends", "play.example.org:36100", "", 200)
	addServer(t, f, "Spare", "spare.example.org:1", "", 200)
	addGame(t, f, "One", "play.example.org:36100", "", "", 200)
	addGame(t, f, "Two", "play.example.org:36100", "", "", 200)
	callUI(t, f, f.token, "/api/games/remove", map[string]string{"name": "Two"}, 200)
	callUI(t, f, f.token, "/api/servers/remove", map[string]string{"server": "spare.example.org:1", "status_url": ""}, 200)
	callUI(t, f, f.token, "/api/games/add", map[string]any{"name": "Uno", "server": "play.example.org:36100", "status_url": "", "player_name": "", "replace": "One"}, 200)
	file := readRecentFile(t, f)
	if len(file.Games) != 1 || file.Games[0].Name != "Uno" || len(file.Servers) != 1 || file.Servers[0].Server != "play.example.org:36100" {
		t.Fatalf("recent.json after removals and a rename: %+v", file)
	}
}

// The file is read strictly and is only a hint: anything this app would not write is ignored, the app starts with no
// record, and the next write replaces the file.
func TestRecentFileIsStrictAndOnlyAHint(t *testing.T) {
	ok := `{"version":1,"games":[{"name":"One","at":5}],"servers":[{"server":"play.example.org:1","status_url":"","at":6}]}`
	if _, err := parseRecent(strings.NewReader(ok)); err != nil {
		t.Fatal(err)
	}
	many := func(n int) string {
		var rows []string
		for i := 0; i < n; i++ {
			rows = append(rows, `{"name":"G`+strings.Repeat("x", i)+`","at":1}`)
		}
		return `{"version":1,"games":[` + strings.Join(rows, ",") + `],"servers":[]}`
	}
	if _, err := parseRecent(strings.NewReader(many(games.MaxEntries))); err != nil {
		t.Fatal(err)
	}
	for name, bad := range map[string]string{
		"unknown field":  `{"version":1,"games":[],"servers":[],"opened":{}}`,
		"version":        `{"version":2,"games":[],"servers":[]}`,
		"after the end":  ok + `{}`,
		"too many":       many(games.MaxEntries + 1),
		"repeated game":  `{"version":1,"games":[{"name":"A","at":1},{"name":"A","at":2}],"servers":[]}`,
		"no time":        `{"version":1,"games":[{"name":"A","at":0}],"servers":[]}`,
		"control":        `{"version":1,"games":[{"name":"A\u0007","at":1}],"servers":[]}`,
		"empty server":   `{"version":1,"games":[],"servers":[{"server":"","status_url":"","at":1}]}`,
		"repeated pair":  `{"version":1,"games":[],"servers":[{"server":"a:1","status_url":"","at":1},{"server":"a:1","status_url":"","at":2}]}`,
		"not an object":  `[]`,
		"too large file": `{"version":1,"games":[],"servers":[]}` + strings.Repeat(" ", maxRecentBytes),
	} {
		if _, err := parseRecent(strings.NewReader(bad)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	f := serveUI(t)
	saveRole(t, f, "play", nil)
	path := recentPathFor(f.server.opts.ConfigPath)
	if err := os.WriteFile(path, []byte(`{"version":9}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if v := newRecentStore(f.server.opts.ConfigPath).view(); len(v.Games) != 0 || len(v.Servers) != 0 {
		t.Fatalf("an unreadable file gave times: %+v", v)
	}
	f.server.recent = newRecentStore(f.server.opts.ConfigPath)
	addServer(t, f, "Friends", "play.example.org:36100", "", 200)
	if file := readRecentFile(t, f); len(file.Servers) != 1 {
		t.Fatalf("the unreadable file was not replaced: %+v", file)
	}
}

// Starting a game with Play makes it recent; a Play that only asked to confirm does not.
func TestRecentRecordsAStartedGame(t *testing.T) {
	f, rec := playFixture(t)
	clock(f)
	first, second := makeProgram(t, "first"), makeProgram(t, "second")
	callUI(t, f, f.token, "/api/games/add", gameBody("First", first, nil), 200)
	callUI(t, f, f.token, "/api/games/add", gameBody("Second", second, nil), 200)
	before := recentState(t, f).Games["First"]
	a := pressPlay(t, f, rowPlay(t, f, "First", first), 200)
	if got := recentState(t, f).Games["First"]; a.Confirm == "" || got != before {
		t.Fatalf("a Play that only asked to confirm was recorded: %d to %d", before, got)
	}
	ok := rowPlay(t, f, "First", first)
	ok["confirm"] = a.Confirm
	pressPlay(t, f, ok, 200)
	if got := recentState(t, f).Games; rec.count() != 1 || got["First"] <= got["Second"] {
		t.Fatalf("after starting First: %d starts, %v", rec.count(), got)
	}
}
