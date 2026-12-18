package config

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

const sample = `# open-net settings
[app]
mode = both
theme = dark

[player]
; the online ID
name = alice_01

[server]
server = play.example.org:36100
status_url = https://play.example.org/status
status_token_file = /etc/open-net/status-token
retries = 3

[later]
anything = goes here
`

func TestParse(t *testing.T) {
	f, err := Parse(strings.NewReader(sample))
	if err != nil {
		t.Fatal(err)
	}
	want := Settings{
		Mode: ModeBoth, Theme: ThemeDark, Name: "alice_01", Server: "play.example.org:36100",
		StatusURL: "https://play.example.org/status", StatusTokenFile: "/etc/open-net/status-token",
	}
	if f.Settings != want {
		t.Fatalf("got %+v\nwant %+v", f.Settings, want)
	}
}

func TestRoundTripKeepsUnknownLines(t *testing.T) {
	f, err := Parse(strings.NewReader(sample))
	if err != nil {
		t.Fatal(err)
	}
	b, err := f.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != sample {
		t.Fatalf("round trip changed the file:\n%s", b)
	}

	f.Name, f.Mode = "bob", ModeHost
	b, err = f.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"mode = host\ntheme = dark\n", "; the online ID\nname = bob\n", "retries = 3\n", "[later]\nanything = goes here\n"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("written file lacks %q:\n%s", want, b)
		}
	}
}

func TestBytesAddsMissingKeys(t *testing.T) {
	cases := []struct {
		name, in string
		set      Settings
		want     string
	}{
		{"empty file", "", Settings{Mode: ModePlay, Server: "h:1"}, "[app]\nmode = play\n\n[server]\nserver = h:1\n"},
		{"into an existing section", "[server]\n# note\n\n[app]\n", Settings{Server: "h:1"}, "[server]\n# note\n\nserver = h:1\n[app]\n"},
		{"unset key that was in the file", "[player]\nname = carol\n", Settings{}, "[player]\nname =\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f, err := Parse(strings.NewReader(c.in))
			if err != nil {
				t.Fatal(err)
			}
			f.Settings = c.set
			b, err := f.Bytes()
			if err != nil {
				t.Fatal(err)
			}
			if string(b) != c.want {
				t.Fatalf("got\n%q\nwant\n%q", b, c.want)
			}
		})
	}
}

func TestParseErrors(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"bad mode", "[app]\nmode = spectate\n", "[app] mode"},
		{"bad theme", "[app]\ntheme = blue\n", "[app] theme"},
		{"bad setup_done", "[app]\nsetup_done = yes\n", "[app] setup_done"},
		{"short name", "[player]\nname = ab\n", "[player] name"},
		{"name with a space", "[player]\nname = a b c\n", "[player] name"},
		{"server without port", "[server]\nserver = example.org\n", "[server] server"},
		{"server port 0", "[server]\nserver = example.org:0\n", "[server] server"},
		{"status url scheme", "[server]\nstatus_url = ftp://x/\n", "[server] status_url"},
		{"set twice", "[app]\nmode = play\nmode = host\n", "line 3: [app] mode is set twice"},
		{"key outside a section", "mode = play\n", "line 1: key \"mode\" is outside a section"},
		{"no equals sign", "[app]\nmode play\n", "line 2:"},
		{"broken header", "[app\n", "line 1: section header"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := Parse(strings.NewReader(c.in))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want an error containing %q", err, c.want)
			}
		})
	}
}

func TestParseAcceptsCRLFAndSpacing(t *testing.T) {
	f, err := Parse(strings.NewReader("[app]\r\n  mode=host  \r\n[ player ]\r\nname = dave\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	if f.Mode != ModeHost || f.Name != "dave" {
		t.Fatalf("got %+v", f.Settings)
	}
}

func TestPathFor(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	cases := []struct {
		name, goos string
		env        map[string]string
		home, want string
	}{
		{"xdg", "linux", map[string]string{"XDG_CONFIG_HOME": "/x"}, "/h", filepath.Join("/x", "open-net", FileName)},
		{"relative xdg is ignored", "linux", map[string]string{"XDG_CONFIG_HOME": "rel"}, "/h", filepath.Join("/h", ".config", "open-net", FileName)},
		{"home", "darwin", nil, "/h", filepath.Join("/h", ".config", "open-net", FileName)},
		{"windows", "windows", map[string]string{"AppData": `C:\Users\a\AppData\Roaming`, "XDG_CONFIG_HOME": "/x"}, "", filepath.Join(`C:\Users\a\AppData\Roaming`, "open-net", FileName)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := pathFor(c.goos, env(c.env), c.home)
			if err != nil || got != c.want {
				t.Fatalf("got %q, %v; want %q", got, err, c.want)
			}
		})
	}
	if _, err := pathFor("linux", env(nil), ""); err == nil {
		t.Fatal("no home and no XDG_CONFIG_HOME: want an error")
	}
	if _, err := pathFor("windows", env(nil), "/h"); err == nil {
		t.Fatal("windows without AppData: want an error")
	}
}

func TestSaveAndLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "open-net", FileName)
	if _, err := Load(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing file: %v, want ErrNotExist", err)
	}
	f, err := Parse(strings.NewReader(sample))
	if err != nil {
		t.Fatal(err)
	}
	f.Server = "127.0.0.1:36100"
	if err := Save(path, f); err != nil {
		t.Fatal(err)
	}
	if err := Save(path, f); err != nil { // over an existing file
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Settings != f.Settings {
		t.Fatalf("loaded %+v, saved %+v", got.Settings, f.Settings)
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v, want 0600", st.Mode().Perm())
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".*")); len(left) != 0 {
		t.Fatalf("temporary files left: %v", left)
	}
}

func TestSaveRefusesInvalid(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	err := Save(path, &File{Settings: Settings{Mode: "watch"}})
	if err == nil || !strings.Contains(err.Error(), "[app] mode") {
		t.Fatalf("got %v, want an error naming [app] mode", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("an invalid save wrote a file")
	}
}

func TestSetupDoneKeepsUnknownLines(t *testing.T) {
	in := "# mine\n[app]\nmode = play\nsetup_done = false\nfuture = 1\n\n[later]\nanything = goes here\n"
	f, err := Parse(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if f.SetupDone != "false" {
		t.Fatalf("SetupDone = %q, want false", f.SetupDone)
	}
	f.SetupDone = "true"
	b, err := f.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	want := "# mine\n[app]\nmode = play\nsetup_done = true\nfuture = 1\n\n[later]\nanything = goes here\n"
	if string(b) != want {
		t.Fatalf("got:\n%s\nwant:\n%s", b, want)
	}
}

// TestMigrateFromRePSN: the first run after the open-net rename moves the old re-psn folder (settings, profile, saved
// servers) to open-net and renames re-psn.ini; a second run, a new install and an existing new folder change nothing.
func TestMigrateFromRePSN(t *testing.T) {
	root := t.TempDir()
	old := filepath.Join(root, "re-psn")
	if err := os.MkdirAll(filepath.Join(old, "profile"), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"re-psn.ini": "[play]\nserver = a:1\n", "servers.json": "[]", "profile/id": "k"} {
		if err := os.WriteFile(filepath.Join(old, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	p := filepath.Join(root, "open-net", FileName)
	if got := migrateFromRePSN(p); got != p {
		t.Fatalf("path %q, want %q", got, p)
	}
	if b, err := os.ReadFile(p); err != nil || string(b) != "[play]\nserver = a:1\n" {
		t.Fatalf("settings not moved: %q %v", b, err)
	}
	for _, name := range []string{"servers.json", "profile/id"} {
		if _, err := os.Stat(filepath.Join(root, "open-net", name)); err != nil {
			t.Fatalf("%s not moved: %v", name, err)
		}
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("old folder still there: %v", err)
	}
	if got := migrateFromRePSN(p); got != p { // second run: nothing to do
		t.Fatalf("second run %q", got)
	}
	fresh := filepath.Join(t.TempDir(), "open-net", FileName)
	if got := migrateFromRePSN(fresh); got != fresh { // new install
		t.Fatalf("new install %q", got)
	}
	if _, err := os.Stat(filepath.Dir(fresh)); !os.IsNotExist(err) {
		t.Fatalf("a new install must not create the folder here: %v", err)
	}
	both := t.TempDir() // both folders exist: the new one wins, the old one is left alone
	for _, d := range []string{"re-psn", "open-net"} {
		if err := os.MkdirAll(filepath.Join(both, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	bp := filepath.Join(both, "open-net", FileName)
	if got := migrateFromRePSN(bp); got != bp {
		t.Fatalf("both exist: %q", got)
	}
	if _, err := os.Stat(filepath.Join(both, "re-psn")); err != nil {
		t.Fatalf("the old folder must be left when the new one exists: %v", err)
	}
}

func TestWizardSeenOlderReader(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	const older = "[app]\nmode = play\nsetup_done = false\n\n[player]\nname = Test\n"
	if err := os.WriteFile(path, []byte(older), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := Load(path)
	if err != nil || f.WizardSeen != "" || f.SetupDone != "false" {
		t.Fatalf("loading earlier settings: %v", err)
	}
	f.WizardSeen = "true"
	if err := Save(path, f); err != nil {
		t.Fatal(err)
	}
	// The earlier INI reader uses this same parser with no wizard key.
	current := keys
	defer func() { keys = current }()
	keys = slices.DeleteFunc(slices.Clone(current), func(k key) bool { return k.name == "wizard_seen" })
	old, err := Load(path)
	if err != nil || old.Mode != ModePlay || old.SetupDone != "false" || old.Name != "Test" || old.WizardSeen != "" {
		t.Fatalf("earlier reader: %v", err)
	}
	old.Name = "Changed"
	if err := Save(path, old); err != nil {
		t.Fatal(err)
	}
	keys = current
	again, err := Load(path)
	if err != nil || again.WizardSeen != "true" || again.Name != "Changed" {
		t.Fatalf("earlier writer lost the flag: %v", err)
	}
	raw, err := os.ReadFile(path)
	want := strings.Replace(older, "Test", "Changed", 1)
	if err != nil || strings.Replace(string(raw), "wizard_seen = true\n", "", 1) != want {
		t.Fatal("older settings format changed")
	}
	again.WizardSeen = "yes"
	if err := again.Validate(); err == nil {
		t.Fatal("invalid wizard flag accepted")
	}
}
