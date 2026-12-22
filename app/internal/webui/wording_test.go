package webui

import (
	"regexp"
	"strings"
	"testing"
)

// The page's words for four things people misread: the room watching exception, the LAN search, the friends service
// and the connection doctor. Each test checks the shipped page and script text, so a wording that comes back fails here
// by name.

func pageAndScript(t *testing.T) (string, string) {
	t.Helper()
	html, err := assets.ReadFile("assets/index.html")
	if err != nil {
		t.Fatal(err)
	}
	js, err := assets.ReadFile("assets/app.js")
	if err != nil {
		t.Fatal(err)
	}
	return string(html), string(js)
}

// Every sentence that names room watching as the exception to "only when you press a button" also says how to stop it,
// and the page no longer opens with an unqualified "Nothing is contacted".
func TestWordingRoomWatchSaysHowToStop(t *testing.T) {
	html, _ := pageAndScript(t)
	const exception = "you chose to show rooms for, which the app asks about every 30 seconds or so while this window is open."
	const stop = "To stop that, untick Show this server's rooms on that server's page."
	rest, n := html, 0
	for {
		i := strings.Index(rest, exception)
		if i < 0 {
			break
		}
		n++
		rest = rest[i+len(exception):]
		end := strings.IndexByte(rest, '<')
		if end < 0 {
			end = len(rest)
		}
		if !strings.HasPrefix(strings.TrimSpace(rest[:end]), stop) {
			t.Errorf("room watching exception %d does not say how to stop it: want %q right after it, got %q", n, stop, rest[:min(end, 120)])
		}
	}
	if n != 3 {
		t.Errorf("room watching exception: want it in the setup lede, the Saved servers note and the glossary (3), found %d", n)
	}
	if strings.Contains(html, "Nothing is contacted until you press a button, except") {
		t.Error(`setup lede still opens with "Nothing is contacted until you press a button, except"`)
	}
}

// The LAN buttons say what they find; the broadcast is explained in the confirm step, not in the button.
func TestWordingLANButtonNamesNearbyServers(t *testing.T) {
	html, _ := pageAndScript(t)
	for _, id := range []string{"lan-find", "servers-find"} {
		m := regexp.MustCompile(`id="` + id + `"[^>]*>([^<]*)</button>`).FindStringSubmatch(html)
		if m == nil {
			t.Errorf("LAN button %s not found", id)
			continue
		}
		if m[1] != "Find nearby servers" {
			t.Errorf("LAN button %s reads %q, want %q", id, m[1], "Find nearby servers")
		}
	}
	if strings.Contains(html, "broadcasts to this subnet") {
		t.Error(`LAN button text still says "broadcasts to this subnet"`)
	}
	confirm := regexp.MustCompile(`<div class="callout" id="lan-confirm" hidden><p>([^<]*)</p>`).FindStringSubmatch(html)
	if confirm == nil || !strings.Contains(confirm[1], "sends one broadcast message to every computer on this network") {
		t.Error("LAN confirm step no longer explains the broadcast before it is sent")
	}
}

// The service that keeps friend lists is the "friends service" on screen; "relay" is kept for game traffic on a host.
func TestWordingFriendsServiceNotRelay(t *testing.T) {
	html, js := pageAndScript(t)
	friendRelay := regexp.MustCompile(`(?i)friends? relay`)
	for name, text := range map[string]string{"index.html": html, "app.js": js} {
		for _, hit := range friendRelay.FindAllString(text, -1) {
			t.Errorf("friends service: %s still shows %q", name, hit)
		}
	}
	for _, old := range []string{
		"Refresh from relay", "Choose relay / trust settings", "Saving a relay does", "No account on a relay",
		"registers with no relay", "another relay's approvals", "across relays", "on this relay", "from each relay",
		`id="setting-social-origin" type="url" maxlength="2048" autocomplete="off" placeholder="https://relay.`,
	} {
		if strings.Contains(html, old) || strings.Contains(js, old) {
			t.Errorf("friends service: %q still calls the friends service a relay", old)
		}
	}
	if !strings.Contains(html, `id="friends-refresh" data-mutates>Refresh from friends service</button>`) {
		t.Error(`friends service: the Friends page refresh button does not read "Refresh from friends service"`)
	}
	if !strings.Contains(html, `<p id="friend-origin" class="mono break">No friends service selected</p>`) {
		t.Error(`friends service: the empty friends service line does not read "No friends service selected"`)
	}
}

// The doctor button and the unsaved-edits note name the saved server the doctor checks.
func TestWordingDoctorNamesSavedServer(t *testing.T) {
	html, js := pageAndScript(t)
	if !strings.Contains(html, `<button type="button" id="doctor-run" data-mutates>Run connection doctor on the saved server</button>`) {
		t.Error(`doctor button: the page's label does not name the saved server ("Run connection doctor on the saved server")`)
	}
	if !strings.Contains(js, "function doctorLabel(server) { return 'Run connection doctor on ' + (server ? clean(server) : 'the saved server'); }") {
		t.Error("doctor button: app.js has no doctorLabel that puts the saved server's address in the label")
	}
	if !strings.Contains(js, "text('doctor-run', doctorLabel(server));") {
		t.Error("doctor button: renderDoctor does not set the label from doctorLabel(server)")
	}
	if strings.Contains(js, "'Save & check the server first; the doctor checks the saved game server.'") {
		t.Error("doctor unsaved note: still the old note that names neither the unsaved form nor the saved server")
	}
	if !strings.Contains(js, "text('doctor-dirty', doctorGate(playDirty, state.settings.server));") {
		t.Error("doctor unsaved note: doctorGate is not given the saved game server")
	}
	if !strings.Contains(js, "'The Game server form above has unsaved edits. '") {
		t.Error("doctor unsaved note: does not say which edits are unsaved (the Game server form above)")
	}
}
