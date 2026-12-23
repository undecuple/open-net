package tui

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/undecuple/open-net/app/internal/config"
	"github.com/undecuple/open-net/app/internal/host"
)

func TestMain(m *testing.M) {
	if record := os.Getenv("TUITEST_HOST_RECORD"); record != "" {
		os.Exit(fakeHostChild(record, os.Args[1:])) // started by the Manager of hostModel
	}
	os.Exit(m.Run())
}

// fakeHostChild stands in for the server when a host.Manager starts this test binary. It adds its arguments to the record as
// one JSON line, never binds the game address, and answers the Manager's readiness check on 127.0.0.1 until it is stopped.
func fakeHostChild(record string, args []string) int {
	at := slices.Index(args, "-http-addr-file")
	if at < 0 || at+1 >= len(args) {
		return 3
	}
	line, _ := json.Marshal(args)
	f, err := os.OpenFile(record, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return 4
	}
	if _, err = f.Write(append(line, '\n')); f.Close() != nil || err != nil {
		return 4
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return 5
	}
	token := os.Getenv("OPEN_NET_HTTP_TOKEN")
	go http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		fmt.Fprint(w, `{"version":"fake","clients":0,"relay":false}`)
	}))
	path := args[at+1] // the Manager refuses a half-written report, so the file appears whole
	if os.WriteFile(path+".tmp", []byte(ln.Addr().String()+"\n"), 0o600) != nil || os.Rename(path+".tmp", path) != nil {
		return 6
	}
	time.Sleep(time.Minute)
	return 0
}

// hostModel is the terminal app on its Host page, with fakeHostChild as the server. starts lists the arguments of every
// server started, oldest first.
func hostModel(t *testing.T, set config.Settings) (m Model, starts func() [][]string) {
	t.Helper()
	record := filepath.Join(t.TempDir(), "starts")
	t.Setenv("TUITEST_HOST_RECORD", record)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	manager := host.New(self)
	t.Cleanup(func() { _ = manager.Close() })
	return hostPage(t, manager, set), func() [][]string {
		t.Helper()
		b, err := os.ReadFile(record)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		var out [][]string
		for _, line := range strings.Split(string(b), "\n") {
			var args []string
			if json.Unmarshal([]byte(line), &args) == nil {
				out = append(out, args)
			}
		}
		return out
	}
}

func hostPage(t *testing.T, manager *host.Manager, set config.Settings) Model {
	t.Helper()
	m := New(Options{Path: filepath.Join(t.TempDir(), config.FileName), File: &config.File{Settings: set}, Fetcher: &fake{}, Now: ticking(), Host: manager})
	m = drive(t, m, tea.WindowSizeMsg{Width: 120, Height: 40})
	m = drive(t, m, keys("9", "enter")...)
	mustShow(t, m, "Your hosted server")
	return m
}

const hostPrompt = "Start the server on this bind address? [y/N]"

// The Host page is only there for someone who hosts, and a host who does not play has no player pages: neither the number
// keys nor the arrows reach one that is not on offer.
func TestHostPageOnOffer(t *testing.T) {
	player := []pane{paneOverview, paneRooms, paneBoards, paneSettings, paneHelp, paneProfile, paneTrophies, paneFriends}
	for _, tc := range []struct {
		mode config.Mode
		want []pane
	}{
		{config.ModePlay, player},
		{config.ModeHost, []pane{paneOverview, paneSettings, paneHelp, paneHost}},
		{config.ModeBoth, append(slices.Clone(player), paneHost)},
	} {
		t.Run(string(tc.mode), func(t *testing.T) {
			m := homeModel(t, &fake{}, config.Settings{Mode: tc.mode, Name: "alice_01"})
			for i := range paneNames {
				at := m
				at.menu = paneOverview
				if p := pane(i); slices.Contains(tc.want, p) {
					at.menu = tc.want[len(tc.want)-1]
					if at = drive(t, at, keys(fmt.Sprint(i+1))...); at.menu != p {
						t.Errorf("key %d went to %s, not %s", i+1, paneNames[at.menu], paneNames[p])
					}
				} else if at = drive(t, at, keys(fmt.Sprint(i+1))...); at.menu != paneOverview {
					t.Errorf("key %d opened %s", i+1, paneNames[at.menu])
				}
			}
			m.menu = paneOverview
			for _, dir := range []string{"down", "up"} {
				got := []pane{m.menu}
				for range len(tc.want) - 1 {
					m = drive(t, m, keys(dir)...)
					got = append(got, m.menu)
				}
				want := slices.Clone(tc.want)
				if dir == "up" {
					slices.Reverse(want)
				}
				if !slices.Equal(got, want) {
					t.Errorf("%s: %v, want %v", dir, got, want)
				}
			}
		})
	}
}

// Without a server program there is nothing to start, and the page says so.
func TestHostPageWithoutAServerProgram(t *testing.T) {
	set := config.Settings{Mode: config.ModeHost}
	missing := host.New(filepath.Join(t.TempDir(), "open-net-host"))
	defer missing.Close()
	for name, manager := range map[string]*host.Manager{"no manager": nil, "missing program": missing} {
		m := hostPage(t, manager, set)
		mustShow(t, m, "Server component missing. Use the complete app package.", "Game TCP/UDP bind: 127.0.0.1:36100", "Relay: false")
		mustNotShow(t, m, "Stopped.")
		if manager == nil {
			if m = drive(t, m, keys("s", "y", "x")...); m.hostConfirm || m.hostLoading {
				t.Errorf("%s: a key did something: confirm %v, loading %v", name, m.hostConfirm, m.hostLoading)
			}
		}
	}
}

// Starting asks first, and only y goes on: every other key drops the question and starts nothing.
func TestHostStartAsksFirst(t *testing.T) {
	m, starts := hostModel(t, config.Settings{Mode: config.ModeHost})
	mustShow(t, m, "Stopped. Starting requires explicit confirmation.")
	mustNotShow(t, m, hostPrompt)
	for _, key := range []string{"n", "Y", "enter", "s", "x"} {
		m = drive(t, m, keys("s")...)
		mustShow(t, m, hostPrompt, "A LAN/public bind is reachable by other machines.")
		next, cmd := m.Update(press(key))
		m = next.(Model)
		if cmd != nil || m.hostLoading {
			t.Fatalf("%q after the question did something", key)
		}
		mustNotShow(t, m, hostPrompt)
	}
	if m = drive(t, m, keys("y")...); m.hostLoading || len(starts()) != 0 || m.opt.Host.View().Running {
		t.Fatalf("y with no question, or another key, started a server: %q", starts())
	}
}

// A confirmed start uses the saved bind address and relay setting, the page shows the running server, and x stops it.
func TestHostStartAndStop(t *testing.T) {
	for _, tc := range []struct {
		name, saved, relay string
		address, relayArg  string
	}{
		{"defaults", "", "", "127.0.0.1:36100", "-relay=false"},
		{"saved settings", "0.0.0.0:36200", "true", "0.0.0.0:36200", "-relay=true"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, starts := hostModel(t, config.Settings{Mode: config.ModeHost, HostAddress: tc.saved, HostRelay: tc.relay})
			mustShow(t, m, "Game TCP/UDP bind: "+tc.address, "Relay: "+strings.TrimPrefix(tc.relayArg, "-relay="))
			next, cmd := drive(t, m, keys("s")...).Update(press("y"))
			m = next.(Model)
			if cmd == nil || !m.hostLoading {
				t.Fatal("y did not start the server")
			}
			mustShow(t, m, "Working…")
			for _, key := range []string{"s", "x"} { // no second action while one is running
				if again, cmd := m.Update(press(key)); cmd != nil || again.(Model).hostConfirm {
					t.Errorf("%q was taken while the start was running", key)
				}
			}
			before := time.Now().Truncate(time.Second)
			m = drive(t, m, cmd())
			mustShow(t, m, "Hosting on "+tc.address, "Closing this app stops its owned server.")
			mustNotShow(t, m, "Working…", "Host action:", "Stopped.", hostPrompt)
			got := starts()
			if len(got) != 1 || !slices.Contains(got[0], tc.relayArg) || got[0][slices.Index(got[0], "-addr")+1] != tc.address {
				t.Fatalf("started with %q, want once with -addr %s and %s", got, tc.address, tc.relayArg)
			}
			started := ""
			for _, line := range m.hostLines() {
				if s, ok := strings.CutPrefix(line, "Started "); ok {
					started = s
				}
			}
			if at, err := time.Parse(time.RFC3339, started); err != nil || !rfc3339UTC.MatchString(started) || at.Before(before) || at.After(time.Now()) {
				t.Errorf("start time %q: want RFC 3339 in UTC, from %v to now (%v)", started, before.UTC(), err)
			}

			m = drive(t, m, keys("x")...)
			mustShow(t, m, "Server stopped", "Stopped. Starting requires explicit confirmation.")
			mustNotShow(t, m, "Hosting on", "Working…", "Host action:")
			if m.opt.Host.View().Running || len(starts()) != 1 {
				t.Fatalf("after x: running %v, starts %q", m.opt.Host.View().Running, starts())
			}
		})
	}
}

// The page shows why a start failed until the next action works.
func TestHostStartFailureIsShown(t *testing.T) {
	m, starts := hostModel(t, config.Settings{Mode: config.ModeHost, HostAddress: "play.example.org:36100"})
	m = drive(t, m, keys("s", "y")...)
	mustShow(t, m, "Host action: host address must be a literal IP and port", "Stopped.")
	mustNotShow(t, m, "Working…", "Hosting on")
	if len(starts()) != 0 {
		t.Fatalf("started %q", starts())
	}
	m.set.HostAddress = "127.0.0.1:36100"
	m = drive(t, m, keys("s", "y")...)
	mustShow(t, m, "Hosting on 127.0.0.1:36100")
	mustNotShow(t, m, "Host action:")
}
