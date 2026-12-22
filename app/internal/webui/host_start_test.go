package webui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/undecuple/open-net/app/framework"
	"github.com/undecuple/open-net/app/internal/config"
	"github.com/undecuple/open-net/app/internal/host"
)

const (
	confirmPublicRefusal = "Confirm the game server can be reached on the selected network interface"
	inviteStoppedRefusal = "Start the owned host before listing addresses for friends"
	badAddressRefusal    = "host address must be a literal IP and port"
	malformedRefusal     = "Unknown or invalid action field"
)

func TestMain(m *testing.M) {
	if record := os.Getenv("WEBUITEST_HOST_RECORD"); record != "" {
		os.Exit(fakeHostChild(record, os.Getenv("WEBUITEST_HOST_SILENT") != "", os.Args[1:])) // started by the Manager of newHostServer
	}
	os.Exit(m.Run())
}

// fakeHostChild stands in for the server when a host.Manager starts this test binary (WEBUITEST_HOST_RECORD set). It adds
// its arguments to the record as one JSON line and never binds the game address it was given. It then answers the
// Manager's readiness check on 127.0.0.1, or, when silent, never reports a status address, so that Start keeps waiting.
func fakeHostChild(record string, silent bool, args []string) int {
	line, _ := json.Marshal(args)
	f, err := os.OpenFile(record, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return 3
	}
	_, err = f.Write(append(line, '\n'))
	if f.Close() != nil || err != nil {
		return 3
	}
	if !silent {
		at := slices.Index(args, "-http-addr-file")
		if at < 0 || at+1 >= len(args) {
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
		// The Manager refuses a half-written report, so the file appears whole.
		path := args[at+1]
		if os.WriteFile(path+".tmp", []byte(ln.Addr().String()+"\n"), 0o600) != nil || os.Rename(path+".tmp", path) != nil {
			return 6
		}
	}
	time.Sleep(time.Minute)
	return 0
}

// newHostServer is a Server in Host mode whose owned host is fakeHostChild. starts lists the arguments of every child the
// Manager has started, oldest first.
func newHostServer(t *testing.T) (s *Server, starts func() [][]string) {
	t.Helper()
	record := filepath.Join(t.TempDir(), "starts")
	t.Setenv("WEBUITEST_HOST_RECORD", record)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	s = newSetupServer(t)
	s.host = host.New(self)
	t.Cleanup(func() { _ = s.host.Close() })
	setHost(s, config.ModeHost, "", false)
	return s, func() [][]string {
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

// setHost changes the settings in memory, which also allows an address the settings checker would refuse.
func setHost(s *Server, mode config.Mode, address string, relay bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.file.Mode, s.file.HostAddress, s.file.HostRelay = mode, address, fmt.Sprint(relay)
}

func hostAction(ctx context.Context, s *Server, action, body string) ([]byte, error) {
	w := httptest.NewRecorder()
	err := s.actionRequest(w, httptest.NewRequestWithContext(ctx, "POST", "/api/host/"+action, strings.NewReader(body)))
	return w.Body.Bytes(), err
}

// wantNoStart fails when the Manager was asked to start a child: none ran and its view is still that of a new Manager.
func wantNoStart(t *testing.T, s *Server, starts func() [][]string, when string) {
	t.Helper()
	if got := starts(); len(got) != 0 {
		t.Errorf("%s: the host was started with %q", when, got)
	}
	if v := s.host.View(); v != (host.View{Available: true}) {
		t.Errorf("%s: the host manager was touched: %+v", when, v)
	}
}

// wantOneStart fails unless exactly one child ran, with this game address and relay setting, and is running.
func wantOneStart(t *testing.T, s *Server, starts func() [][]string, address string, relay bool) {
	t.Helper()
	got := starts()
	if len(got) != 1 {
		t.Fatalf("%s: the host was started %d times, want once", address, len(got))
	}
	if at := slices.Index(got[0], "-addr"); at < 0 || at+1 >= len(got[0]) || got[0][at+1] != address {
		t.Errorf("%s: the host was not started on the saved address: %q", address, got[0])
	}
	if want := fmt.Sprintf("-relay=%v", relay); !slices.Contains(got[0], want) {
		t.Errorf("%s: the host was not started with the saved relay setting %s: %q", address, want, got[0])
	}
	if v := s.host.View(); !v.Running || v.Address != address {
		t.Errorf("%s: the host is not running there: %+v", address, v)
	}
}

// TestHostStartBeyondLoopbackNeedsConfirmation: a saved address other computers can reach, or one that is not an IP and
// port at all, is refused until the request says confirm_public, and the refusal comes before the host manager.
func TestHostStartBeyondLoopbackNeedsConfirmation(t *testing.T) {
	for _, tc := range []struct {
		address string
		relay   bool
		usable  bool // a literal IP and port, which the host manager takes
	}{
		{"0.0.0.0:36100", true, true}, // every interface, the usual way to host for others
		{"[::]:36100", false, true},
		{"192.0.2.10:36100", true, true},
		{"198.51.100.7:36100", false, true},
		{"[2001:db8::10]:36100", true, true},
		// The settings checker refuses these; the start must not take one for loopback should it get there.
		{"play.example.org:36100", false, false},
		{"localhost:36100", false, false},
		{":36100", false, false},
		{"127.0.0.1", false, false},
		{"192.0.2.10", false, false},
		{"not an address", false, false},
	} {
		t.Run(tc.address, func(t *testing.T) {
			s, starts := newHostServer(t)
			setHost(s, config.ModeHost, tc.address, tc.relay)
			for _, body := range []string{`{}`, `{"confirm_public":false}`, `{"confirm_public":null}`} {
				if _, err := hostAction(t.Context(), s, "start", body); err == nil || err.Error() != confirmPublicRefusal {
					t.Errorf("start with %s: %v, want the request for confirmation", body, err)
				}
				wantNoStart(t, s, starts, "start with "+body)
			}
			for _, body := range []string{`{"confirm_public":"true"}`, `{"confirm_public":true,"extra":1}`} {
				if _, err := hostAction(t.Context(), s, "start", body); err == nil || err.Error() != malformedRefusal {
					t.Errorf("malformed start %s: %v, want the request refused as malformed", body, err)
				}
				wantNoStart(t, s, starts, "malformed start "+body)
			}
			if t.Failed() {
				return
			}
			_, err := hostAction(t.Context(), s, "start", `{"confirm_public":true}`)
			if !tc.usable {
				// Confirmed, it reaches the host manager, whose own refusal comes back.
				if err == nil || err.Error() != badAddressRefusal {
					t.Errorf("confirmed start: %v, want the host manager's refusal", err)
				}
				wantNoStart(t, s, starts, "confirmed start")
				return
			}
			if err != nil {
				t.Fatalf("confirmed start: %v", err)
			}
			wantOneStart(t, s, starts, tc.address, tc.relay)
		})
	}
}

func TestHostStartOnLoopbackNeedsNoConfirmation(t *testing.T) {
	for _, tc := range []struct {
		saved, want string
		relay       bool
	}{
		{"127.0.0.1:36100", "127.0.0.1:36100", false},
		{"127.1.2.3:36100", "127.1.2.3:36100", true},
		{"[::1]:36100", "[::1]:36100", true},
		{"", defaultHostAddress, false},
	} {
		t.Run("saved "+tc.saved, func(t *testing.T) {
			s, starts := newHostServer(t)
			setHost(s, config.ModeHost, tc.saved, tc.relay)
			b, err := hostAction(t.Context(), s, "start", `{}`)
			if err != nil {
				t.Fatalf("start on loopback without confirm_public: %v", err)
			}
			wantOneStart(t, s, starts, tc.want, tc.relay)
			var state State
			if err := json.Unmarshal(b, &state); err != nil || !state.Host.Running || state.Host.Address != tc.want {
				t.Errorf("the answer does not show the running host: %+v %v", state.Host, err)
			}
		})
	}
}

func TestHostStopStopsTheChild(t *testing.T) {
	s, starts := newHostServer(t)
	if _, err := hostAction(t.Context(), s, "start", `{}`); err != nil {
		t.Fatal("start on loopback:", err)
	}
	wantOneStart(t, s, starts, defaultHostAddress, false)
	if _, err := hostAction(t.Context(), s, "stop", `{"extra":1}`); err == nil || err.Error() != malformedRefusal || !s.host.View().Running {
		t.Fatalf("a malformed stop was accepted: %v", err)
	}
	b, err := hostAction(t.Context(), s, "stop", `{}`)
	if err != nil {
		t.Fatal("stop on loopback:", err)
	}
	if v := s.host.View(); v.Running || v.Message != "Server stopped" {
		t.Errorf("stop left the host as it was: %+v", v)
	}
	var state State
	if err := json.Unmarshal(b, &state); err != nil || state.Host.Running || state.Host.Message != "Server stopped" {
		t.Errorf("the answer does not show the stopped host: %+v %v", state.Host, err)
	}
}

// TestHostStopReturnsTheManagersError: Stop fails when its request ends while the Manager is still busy. A start whose
// child never reports in keeps it busy, so a stop that is already cancelled must fail, and must say so.
func TestHostStopReturnsTheManagersError(t *testing.T) {
	s, starts := newHostServer(t)
	t.Setenv("WEBUITEST_HOST_SILENT", "1")
	startCtx, cancelStart := context.WithCancel(t.Context())
	defer cancelStart()
	started := make(chan error, 1)
	go func() {
		_, err := hostAction(startCtx, s, "start", `{}`)
		started <- err
	}()
	for deadline := time.Now().Add(4 * time.Second); len(starts()) == 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the silent child did not run")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := hostAction(ctx, s, "stop", `{}`); !errors.Is(err, context.Canceled) {
		t.Errorf("a stop the host manager refused answered %v, want its error", err)
	}
	cancelStart()
	if err := <-started; err == nil {
		t.Error("a start whose child never reported in succeeded")
	}
}

// TestHostInviteRefusedUnlessRunning: a stopped host keeps its last address, so only the running check stops the page from
// offering friends an address where nothing listens.
func TestHostInviteRefusedUnlessRunning(t *testing.T) {
	s, _ := newHostServer(t)
	s.addrs = func() ([]net.IP, error) { t.Error("this computer's addresses were read"); return nil, nil }
	refused := func(when string) {
		t.Helper()
		if b, err := hostAction(t.Context(), s, "invite", `{}`); err == nil || err.Error() != inviteStoppedRefusal {
			t.Errorf("invite %s: %v %s, want the request to start the host", when, err, b)
		}
	}
	refused("before any start")
	if _, err := hostAction(t.Context(), s, "start", `{}`); err != nil {
		t.Fatal("start on loopback:", err)
	}
	b, err := hostAction(t.Context(), s, "invite", `{}`)
	var got Invite
	if err != nil || json.Unmarshal(b, &got) != nil || !got.LoopbackOnly {
		t.Errorf("invite while running on loopback: %s %v", b, err)
	}
	if _, err := hostAction(t.Context(), s, "stop", `{}`); err != nil {
		t.Fatal("stop on loopback:", err)
	}
	if v := s.host.View(); v.Address != defaultHostAddress {
		t.Fatalf("the stopped host forgot its address, so this test proves nothing: %+v", v)
	}
	refused("after a stop")
}

// TestHostStartAndStopNeedTheHostRole: Play, or no workspace chosen yet, may neither start nor stop the owned host.
func TestHostStartAndStopNeedTheHostRole(t *testing.T) {
	for _, mode := range []config.Mode{"", config.ModePlay} {
		s, starts := newHostServer(t)
		setHost(s, mode, "", false)
		if _, err := hostAction(t.Context(), s, "start", `{"confirm_public":true}`); !errors.Is(err, framework.ErrUnauthorized) {
			t.Errorf("start in mode %q: %v, want unauthorized", mode, err)
		}
		wantNoStart(t, s, starts, fmt.Sprintf("start in mode %q", mode))
	}
	s, _ := newHostServer(t)
	for _, mode := range []config.Mode{config.ModeHost, config.ModeBoth} {
		setHost(s, mode, "", false)
		if _, err := hostAction(t.Context(), s, "start", `{}`); err != nil {
			t.Fatalf("start in mode %q: %v", mode, err)
		}
		for _, other := range []config.Mode{"", config.ModePlay} {
			setHost(s, other, "", false)
			if _, err := hostAction(t.Context(), s, "stop", `{}`); !errors.Is(err, framework.ErrUnauthorized) {
				t.Errorf("stop in mode %q: %v, want unauthorized", other, err)
			}
			if !s.host.View().Running {
				t.Fatalf("stop in mode %q stopped the host", other)
			}
		}
		setHost(s, mode, "", false)
		if _, err := hostAction(t.Context(), s, "stop", `{}`); err != nil || s.host.View().Running {
			t.Fatalf("stop in mode %q: %v", mode, err)
		}
	}
}
