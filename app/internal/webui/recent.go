package webui

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/undecuple/open-net/app/internal/games"
	"github.com/undecuple/open-net/app/internal/servers"
)

// RecentFileName is the file, beside the settings file, that remembers when each saved game and server was last opened in
// the sidebar, added, or (a game) started with Play. The sidebar's short lists show the most recent four of each. It is
// only a hint: an unreadable file counts as empty and is replaced at the next write. It is a file of its own, so the
// settings file, games.json, servers.json, games-last.json and the check history keep their formats; an older app never
// reads it. It holds names, addresses and times only.
const RecentFileName = "recent.json"

// recentVersion is the version of the recent file format.
const recentVersion = 1

// maxRecentBytes is the largest recent file the app reads: a full list of each kind with the longest values fits.
const maxRecentBytes = 512 << 10

type recentGame struct {
	Name string `json:"name"`
	At   int64  `json:"at"`
}

// RecentServer is a saved server, by its address pair, and when it was last opened or added.
type RecentServer struct {
	Server    string `json:"server"`
	StatusURL string `json:"status_url"`
	At        int64  `json:"at"`
}

type recentFormat struct {
	Version int            `json:"version"`
	Games   []recentGame   `json:"games"`
	Servers []RecentServer `json:"servers"`
}

// Recent is the recent part of the app state: Unix milliseconds per game name and per saved server. The page adds each
// server's last check (from the check history) itself, so a check is never written here.
type Recent struct {
	Games   map[string]int64 `json:"games"`
	Servers []RecentServer   `json:"servers"`
}

// recentPathFor returns where the recent file lives for a settings file path: beside it, like the game list.
func recentPathFor(settingsPath string) string {
	return filepath.Join(filepath.Dir(settingsPath), RecentFileName)
}

func validRecentName(n string) bool {
	if c := utf8.RuneCountInString(n); c < 1 || c > games.MaxNameRunes || !utf8.ValidString(n) {
		return false
	}
	for _, r := range n {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
			return false
		}
	}
	return true
}

// parseRecent reads a recent file: version 1, known fields only, at most games.MaxEntries games and servers.MaxEntries
// servers, each once, with a valid name or address pair and a time after 1970, at most maxRecentBytes bytes and nothing
// after the JSON value.
func parseRecent(r io.Reader) (recentFormat, error) {
	var f recentFormat
	data, err := io.ReadAll(io.LimitReader(r, maxRecentBytes+1))
	if err != nil {
		return f, err
	}
	if len(data) > maxRecentBytes {
		return f, fmt.Errorf("the recent file is larger than %d KiB", maxRecentBytes>>10)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		return recentFormat{}, fmt.Errorf("the recent file is not valid: %w", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return recentFormat{}, errors.New("the recent file has data after its end")
	}
	if f.Version != recentVersion {
		return recentFormat{}, fmt.Errorf("the recent file has version %d; this app reads version %d", f.Version, recentVersion)
	}
	if len(f.Games) > games.MaxEntries || len(f.Servers) > servers.MaxEntries {
		return recentFormat{}, errors.New("the recent file holds more entries than a list can")
	}
	seen := map[string]bool{}
	for _, g := range f.Games {
		if !validRecentName(g.Name) || g.At <= 0 || seen["g\n"+g.Name] {
			return recentFormat{}, errors.New("the recent file has an invalid or repeated game")
		}
		seen["g\n"+g.Name] = true
	}
	for _, s := range f.Servers {
		key := "s\n" + servers.Key(servers.Entry{Server: s.Server, StatusURL: s.StatusURL})
		if s.Server == "" && s.StatusURL == "" || len(s.Server) > 255 || len(s.StatusURL) > 2048 || !utf8.ValidString(s.Server+s.StatusURL) || s.At <= 0 || seen[key] {
			return recentFormat{}, errors.New("the recent file has an invalid or repeated server")
		}
		seen[key] = true
	}
	return f, nil
}

// recentStore holds the times. A Server built without one (as some tests do) records nothing.
// Its mutex is its own, so recording an opened page never waits for another action.
type recentStore struct {
	mu      sync.Mutex
	path    string
	games   map[string]int64
	servers map[string]RecentServer // by servers.Key
	now     func() time.Time
}

func newRecentStore(configPath string) *recentStore {
	st := &recentStore{path: recentPathFor(configPath), games: map[string]int64{}, servers: map[string]RecentServer{}, now: time.Now}
	fh, err := os.Open(st.path)
	if err != nil {
		return st
	}
	defer fh.Close()
	if f, err := parseRecent(fh); err == nil {
		for _, g := range f.Games {
			st.games[g.Name] = g.At
		}
		for _, s := range f.Servers {
			st.servers[servers.Key(servers.Entry{Server: s.Server, StatusURL: s.StatusURL})] = s
		}
	}
	return st
}

// touch records now for one game (name) or one server (an address pair) and writes the file, keeping only the games in
// liveGames and the servers in liveServers (servers.Key), so the file never outgrows the lists. A failed write is not
// reported: the time is still kept in memory, and the file is only a hint.
func (st *recentStore) touch(name string, server *servers.Entry, liveGames, liveServers map[string]bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	at := st.now().UnixMilli()
	if server != nil {
		key := servers.Key(*server)
		st.servers[key] = RecentServer{Server: server.Server, StatusURL: server.StatusURL, At: at}
	} else {
		st.games[name] = at
	}
	for n := range st.games {
		if !liveGames[n] {
			delete(st.games, n)
		}
	}
	for k := range st.servers {
		if !liveServers[k] {
			delete(st.servers, k)
		}
	}
	f := recentFormat{Version: recentVersion, Games: []recentGame{}, Servers: []RecentServer{}}
	for n, t := range st.games {
		f.Games = append(f.Games, recentGame{n, t})
	}
	for _, s := range st.servers {
		f.Servers = append(f.Servers, s)
	}
	b, err := json.MarshalIndent(f, "", "  ")
	if err == nil {
		_ = writeRecent(st.path, append(b, '\n'))
	}
}

func (st *recentStore) view() Recent {
	if st == nil {
		return Recent{Games: map[string]int64{}, Servers: []RecentServer{}}
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	out := Recent{Games: map[string]int64{}, Servers: []RecentServer{}}
	for n, t := range st.games {
		out.Games[n] = t
	}
	for _, s := range st.servers {
		out.Servers = append(out.Servers, s)
	}
	return out
}

// writeRecent replaces path the way the game list is saved: mode 0600, by atomic replacement.
func writeRecent(path string, b []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // fails harmlessly after the rename
	err = tmp.Chmod(0o600)
	if err == nil {
		_, err = tmp.Write(b)
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// live lists the saved game names and server keys now, for touch.
func (s *Server) live() (map[string]bool, map[string]bool) {
	g, k := map[string]bool{}, map[string]bool{}
	for _, n := range s.games.names() {
		g[n] = true
	}
	for _, key := range s.servers.keys() {
		k[key] = true
	}
	return g, k
}

// recentGameNow records that the saved game name was opened, added or started now.
func (s *Server) recentGameNow(name string) {
	if s.recent == nil {
		return
	}
	g, k := s.live()
	if g[name] {
		s.recent.touch(name, nil, g, k)
	}
}

// recentServerNow records that the saved server e was opened or added now.
func (s *Server) recentServerNow(e servers.Entry) {
	if s.recent == nil {
		return
	}
	g, k := s.live()
	if k[servers.Key(e)] {
		s.recent.touch("", &e, g, k)
	}
}

// recentRequest answers /api/recent: the page opened a saved game's or server's page. It contacts nothing and changes no
// list; it only records the time, so the item joins the sidebar's short list. It runs outside the one-action-at-a-time
// lock, so opening a page never makes another button's action wait or fail.
func (s *Server) recentRequest(w http.ResponseWriter, r *http.Request) error {
	if err := s.role(false); err != nil {
		return err
	}
	var q struct {
		Game      *string `json:"game"`
		Server    *string `json:"server"`
		StatusURL *string `json:"status_url"`
	}
	if err := decode(r, &q); err != nil {
		return err
	}
	switch {
	case q.Game != nil && q.Server == nil && q.StatusURL == nil:
		name := games.Normalize(games.Entry{Name: *q.Game}).Name
		if _, ok := s.games.find(name); !ok {
			return errors.New("That game is not in the list")
		}
		s.recentGameNow(name)
	case q.Game == nil && q.Server != nil && q.StatusURL != nil:
		e := servers.Normalize(servers.Entry{Server: *q.Server, StatusURL: *q.StatusURL})
		saved, ok := s.servers.find(servers.Key(e))
		if !ok {
			return errors.New("That server is not in the list")
		}
		s.recentServerNow(saved)
	default:
		return errors.New("Name one saved game or one saved server")
	}
	writeJSON(w, struct{}{})
	return nil
}
