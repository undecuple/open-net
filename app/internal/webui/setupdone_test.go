package webui

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/undecuple/open-net/app/internal/config"
)

func TestSetupDone(t *testing.T) {
	cases := []struct {
		name string
		set  config.Settings
		want bool
	}{
		{"nothing saved", config.Settings{}, false},
		{"settings file from before the checklist", config.Settings{Mode: config.ModePlay, Name: "alice"}, true},
		{"role and default address, no key", config.Settings{Mode: config.ModeHost, HostAddress: "127.0.0.1:36100"}, true},
		{"stored true wins", config.Settings{SetupDone: "true"}, true},
		{"stored false wins over a server", config.Settings{SetupDone: "false", Server: "play.example.org:36100"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := setupDone(c.set); got != c.want {
				t.Fatalf("setupDone = %v, want %v", got, c.want)
			}
		})
	}
}

func TestUISetupDoneRoundTrip(t *testing.T) {
	f := serveUI(t)
	ini := filepath.Join(f.dir, "open-net.ini")
	read := func() State {
		var st State
		if err := json.Unmarshal(callUI(t, f, f.token, "/api/state", nil, 200), &st); err != nil {
			t.Fatal(err)
		}
		return st
	}
	if read().Settings.SetupDone {
		t.Fatal("a fresh launch with no workspace must offer setup")
	}
	saveRole(t, f, "host", map[string]any{"setup_done": false})
	if read().Settings.SetupDone {
		t.Fatal("the first workspace choice stores false and starts the checklist")
	}
	saveRole(t, f, "host", map[string]any{"setup_done": true})
	if !read().Settings.SetupDone {
		t.Fatal("setup_done true was not kept")
	}
	b, err := os.ReadFile(ini)
	if err != nil || !strings.Contains(string(b), "setup_done = true") {
		t.Fatalf("setup_done not written: %v %s", err, b)
	}
	saveRole(t, f, "host", map[string]any{"setup_done": false})
	if read().Settings.SetupDone {
		t.Fatal("stored false did not win")
	}
}

func TestSetupDoneDefaultForExistingUser(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "private")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	// An older settings file has no setup_done key: the checklist is not shown, with or without a saved server.
	ini := filepath.Join(dir, "open-net.ini")
	if err := os.WriteFile(ini, []byte("[app]\nmode = play\n\n[server]\nserver = 127.0.0.1:36300\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := New(Options{ConfigPath: ini, ProfileDir: filepath.Join(dir, "profile"), ServerBinary: filepath.Join(dir, "missing-server"), Version: "synthetic"})
	if err != nil {
		t.Fatal(err)
	}
	if !s.settings().SetupDone {
		t.Fatal("an existing user is shown the checklist")
	}
}

func newSetupServer(t *testing.T) *Server {
	t.Helper()
	dir := t.TempDir()
	s, err := New(Options{ConfigPath: filepath.Join(dir, config.FileName), ProfileDir: filepath.Join(dir, "profile"), ServerBinary: filepath.Join(dir, "missing")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.cancel)
	return s
}

// Exercise decoding and the state returned by real actions without a listener.
func localPost(t *testing.T, s *Server, route, body string, result any) error {
	t.Helper()
	w := httptest.NewRecorder()
	if err := s.actionRequest(w, httptest.NewRequest("POST", route, strings.NewReader(body))); err != nil {
		return err
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), result) != nil {
		t.Fatalf("invalid response from %s, status %d", route, w.Code)
	}
	return nil
}

func TestWizardSettingsRoundTrip(t *testing.T) {
	s := newSetupServer(t)
	var next State
	if s.settings().SetupDone || s.settings().WizardSeen {
		t.Fatal("missing settings must offer setup")
	}
	for _, done := range []string{"false", "true"} {
		legacy := newSetupServer(t)
		legacy.file.SetupDone = done
		if !legacy.settings().WizardSeen || legacy.settings().SetupDone != (done == "true") {
			t.Fatalf("legacy checklist with setup_done=%s must bypass wizard and keep checklist state", done)
		}
	}
	for _, body := range []string{
		"{\"mode\":\"play\",\"wizard_seen\":true,\"setup_done\":false}",
		"{\"mode\":\"both\",\"setup_done\":true}",
		"{\"mode\":\"play\",\"wizard_seen\":false,\"setup_done\":true}",
	} {
		if err := localPost(t, s, "/api/settings", body, &next); err != nil {
			t.Fatal(err)
		}
		saved, err := config.Load(s.opts.ConfigPath)
		if err != nil || saved.WizardSeen != "true" || !next.Settings.WizardSeen || next.Settings.SetupDone != strings.Contains(body, "\"setup_done\":true") {
			t.Fatalf("wizard flag lost or coupled to checklist: %v", err)
		}
	}
	if newSetupServer(t).settings().WizardSeen {
		t.Fatal("the wizard flag leaked to a separate file")
	}
}
