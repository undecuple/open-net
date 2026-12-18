package framework

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// These tests cover the checks that decide whether stored or imported data is believed: the profile inside a backup,
// the friend-service state on disk, and the profile directory itself. `go test -cover` showed their refusals untested.

// sealed builds a backup archive around any plaintext, the way Export does, so a test can make an archive that
// decrypts fine but holds a profile that must be refused.
func sealed(t *testing.T, plain, pass []byte) []byte {
	t.Helper()
	header := make([]byte, archiveHeader)
	copy(header, "RPSNBAK1")
	if _, err := rand.Read(header[8:]); err != nil {
		t.Fatal(err)
	}
	a, err := archiveAEAD(pass, header[8:24])
	if err != nil {
		t.Fatal(err)
	}
	return a.Seal(header, header[24:36], plain, header)
}

func populated(t *testing.T) profileData {
	t.Helper()
	s := fixtureStore(t, "Synthetic validation player")
	if err := s.InstallCatalog(fixtureCatalog("SYNTHETIC")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Unlock("SYNTHETIC", 7); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return clone(s.data)
}

func rpID(n byte) string { return "rp1-" + hex.EncodeToString(bytes.Repeat([]byte{n}, 32)) }

func TestRestoreRefusesAnAuthenticArchiveWithABadProfile(t *testing.T) {
	pass := []byte("synthetic validation phrase")
	good := populated(t)
	other := rpID(9)
	mutations := map[string]func(*profileData){
		"version 2":                 func(d *profileData) { d.Version = 2 },
		"short seed":                func(d *profileData) { d.Seed = d.Seed[:16] },
		"account id of another key": func(d *profileData) { d.View.AccountID = other },
		"control character label":   func(d *profileData) { d.View.Label = "a\x00b" },
		"empty label":               func(d *profileData) { d.View.Label = "" },
		"label over 128 bytes":      func(d *profileData) { d.View.Label = strings.Repeat("x", 129) },
		"duplicate title":           func(d *profileData) { d.View.Titles = append(d.View.Titles, d.View.Titles[0]) },
		"unlock of a missing trophy": func(d *profileData) {
			d.View.Titles[0].Unlocks = append(d.View.Titles[0].Unlocks[:0:0], Unlock{TrophyID: 99, Unlocked: true, UnlockedAt: 5})
		},
		"unlock repeated": func(d *profileData) {
			u := d.View.Titles[0].Unlocks[0]
			d.View.Titles[0].Unlocks = []Unlock{u, u}
		},
		"unlock not unlocked":   func(d *profileData) { d.View.Titles[0].Unlocks[0].Unlocked = false },
		"unlock without a time": func(d *profileData) { d.View.Titles[0].Unlocks[0].UnlockedAt = 0 },
		"relay for another account": func(d *profileData) {
			d.View.Relays = []RelayView{{Origin: "https://friends.example", FetchedAt: 1, State: SocialState{AccountID: other, Label: "x"}}}
		},
		"relay origin with a path": func(d *profileData) {
			d.View.Relays = []RelayView{{Origin: "https://friends.example/x", FetchedAt: 1, State: SocialState{AccountID: d.View.AccountID, Label: "x"}}}
		},
		"relay with a friend that is also blocked": func(d *profileData) {
			d.View.Relays = []RelayView{{Origin: "https://friends.example", FetchedAt: 1, State: SocialState{AccountID: d.View.AccountID, Label: "x",
				Friends: []Contact{{AccountID: other, Label: "f"}}, Blocked: []string{other}}}}
		},
	}
	// control: the unchanged profile restores, and its cached relays are dropped
	b, _ := json.Marshal(good)
	r, err := Restore(filepath.Join(privateTempDir(t), "ok"), bytes.NewReader(sealed(t, b, pass)), pass)
	if err != nil {
		t.Fatalf("control archive refused: %v", err)
	}
	r.Close()
	for name, mutate := range mutations {
		d := clone(good)
		mutate(&d)
		b, _ := json.Marshal(d)
		dest := filepath.Join(privateTempDir(t), "dest")
		if s, err := Restore(dest, bytes.NewReader(sealed(t, b, pass)), pass); err == nil {
			s.Close()
			t.Errorf("%s: restored", name)
		}
		if _, err := os.Stat(dest); !os.IsNotExist(err) {
			t.Errorf("%s: a refused restore left %s behind", name, dest)
		}
	}
	for name, plain := range map[string]string{
		"not json":      "not json",
		"unknown field": `{"version":1,"extra":1}`,
		"duplicate key": `{"version":1,"version":1}`,
	} {
		if s, err := Restore(filepath.Join(privateTempDir(t), "d"), bytes.NewReader(sealed(t, []byte(plain), pass)), pass); err == nil {
			s.Close()
			t.Errorf("plaintext %s: restored", name)
		}
	}
	// the archive's own header is bound into the seal: changing the salt or nonce must not open it
	arch := sealed(t, b, pass)
	for _, i := range []int{10, 30} {
		x := bytes.Clone(arch)
		x[i] ^= 1
		if s, err := Restore(filepath.Join(privateTempDir(t), "d"), bytes.NewReader(x), pass); err == nil {
			s.Close()
			t.Errorf("header byte %d changed: restored", i)
		}
	}
}

// A restore goes only into a directory that is empty, real and private: never over an existing profile, a file, or a
// link, and never into a directory others can read.
func TestRestoreDestinationRules(t *testing.T) {
	pass := []byte("synthetic destination phrase")
	d := populated(t)
	b, _ := json.Marshal(d)
	arch := sealed(t, b, pass)
	root := t.TempDir()
	try := func(dest string) (*Store, error) { return Restore(dest, bytes.NewReader(arch), pass) }

	full := filepath.Join(root, "full")
	os.Mkdir(full, 0700)
	os.WriteFile(filepath.Join(full, "keep.txt"), []byte("mine"), 0600)
	if _, err := try(full); !errors.Is(err, ErrExists) {
		t.Errorf("non-empty directory: %v, want ErrExists", err)
	}
	if got, _ := os.ReadFile(filepath.Join(full, "keep.txt")); string(got) != "mine" {
		t.Error("a refused restore changed the existing file")
	}
	file := filepath.Join(root, "file")
	os.WriteFile(file, []byte("x"), 0600)
	if _, err := try(file); !errors.Is(err, ErrExists) {
		t.Errorf("a file: %v, want ErrExists", err)
	}
	if runtime.GOOS != "windows" {
		real := filepath.Join(root, "real")
		os.Mkdir(real, 0700)
		link := filepath.Join(root, "link")
		if err := os.Symlink(real, link); err != nil {
			t.Fatal(err)
		}
		if s, err := try(link); err == nil {
			s.Close()
			t.Error("a symlink as destination: restored")
		}
		if es, _ := os.ReadDir(real); len(es) != 0 {
			t.Error("a restore wrote through a symlink")
		}
		for _, mode := range []os.FileMode{0755, 0750, 0770, 0707, 0710} {
			open := filepath.Join(root, "open"+mode.String())
			os.Mkdir(open, 0700)
			os.Chmod(open, mode)
			if s, err := try(open); err == nil {
				s.Close()
				t.Errorf("a directory with mode %v: restored", mode)
			}
			if es, _ := os.ReadDir(open); len(es) != 0 {
				t.Errorf("a restore wrote into a directory with mode %v", mode)
			}
		}
	}
	empty := filepath.Join(root, "empty")
	os.Mkdir(empty, 0700)
	s, err := try(empty)
	if err != nil {
		t.Fatalf("an empty private directory: %v", err)
	}
	s.Close()
	if _, err := try(empty); !errors.Is(err, ErrExists) {
		t.Errorf("a second restore into the same directory: %v, want ErrExists", err)
	}
}

func TestTitleAndTextChecks(t *testing.T) {
	for _, s := range []string{"A", "NPWR00001_00", "a.b-c_d", strings.Repeat("a", 64)} {
		if !titleOK(s) {
			t.Errorf("title %q refused", s)
		}
	}
	for _, s := range []string{"", strings.Repeat("a", 65), "a b", "a/b", "a\\b", "..\x00", "é", "a:b", "a\n"} {
		if titleOK(s) {
			t.Errorf("title %q accepted", s)
		}
	}
}

func TestSocialDiskValidation(t *testing.T) {
	a, b, c := rpID(1), rpID(2), rpID(3)
	valid := func() socialDisk {
		acct := func(l string) *socialAccount { return newAccount(l) }
		d := socialDisk{Version: 1, Accounts: map[string]*socialAccount{a: acct("A"), b: acct("B"), c: acct("C")}}
		d.Accounts[a].Friends[b], d.Accounts[b].Friends[a] = true, true   // friends
		d.Accounts[a].Outgoing[c], d.Accounts[c].Incoming[a] = true, true // a asked c
		return d
	}
	if err := validateSocialDisk(valid()); err != nil {
		t.Fatalf("a consistent state refused: %v", err)
	}
	mut := map[string]func(*socialDisk){
		"version 2":                   func(d *socialDisk) { d.Version = 2 },
		"no accounts map":             func(d *socialDisk) { d.Accounts = nil },
		"bad account id":              func(d *socialDisk) { d.Accounts["x"] = newAccount("X") },
		"nil account":                 func(d *socialDisk) { d.Accounts[rpID(4)] = nil },
		"empty label":                 func(d *socialDisk) { d.Accounts[a].Label = "" },
		"control char in label":       func(d *socialDisk) { d.Accounts[a].Label = "a\tb" },
		"nil list":                    func(d *socialDisk) { d.Accounts[a].Blocked = nil },
		"false entry":                 func(d *socialDisk) { d.Accounts[a].Blocked[c] = false },
		"entry for itself":            func(d *socialDisk) { d.Accounts[a].Blocked[a] = true },
		"entry for an unknown peer":   func(d *socialDisk) { d.Accounts[a].Blocked[rpID(7)] = true },
		"one-sided friendship":        func(d *socialDisk) { delete(d.Accounts[b].Friends, a) },
		"friend that is also blocked": func(d *socialDisk) { d.Accounts[a].Blocked[b] = true },
		"friend who blocked back":     func(d *socialDisk) { d.Accounts[b].Blocked[a] = true },
		"friend that is revoked":      func(d *socialDisk) { d.Accounts[b].Revoked = true },
		"friend also outgoing":        func(d *socialDisk) { d.Accounts[a].Outgoing[b], d.Accounts[b].Incoming[a] = true, true },
		"request with no mirror":      func(d *socialDisk) { delete(d.Accounts[c].Incoming, a) },
		"incoming with no mirror":     func(d *socialDisk) { delete(d.Accounts[a].Outgoing, c) },
		"request to a revoked peer":   func(d *socialDisk) { d.Accounts[c].Revoked = true },
		"request to a blocked peer":   func(d *socialDisk) { d.Accounts[a].Blocked[c] = true },
		"request from a blocker":      func(d *socialDisk) { d.Accounts[c].Blocked[a] = true },
		"revoked with friends": func(d *socialDisk) {
			d.Accounts[a].Revoked = true
		},
		"incoming and outgoing at once": func(d *socialDisk) { d.Accounts[a].Incoming[c], d.Accounts[c].Outgoing[a] = true, true },
		"too many contacts": func(d *socialDisk) {
			for i := 0; i <= MaxContacts; i++ {
				id := "rp1-" + hex.EncodeToString(append(bytes.Repeat([]byte{0xee}, 31), byte(i)))
				d.Accounts[id] = newAccount("P")
				d.Accounts[a].Blocked[id] = true
			}
		},
		"too many accounts": func(d *socialDisk) {
			for i := 0; i <= MaxAccounts; i++ {
				d.Accounts[("rp1-" + hex.EncodeToString(append(bytes.Repeat([]byte{0xdd}, 30), byte(i>>8), byte(i))))] = newAccount("P")
			}
		},
	}
	for name, m := range mut {
		d := valid()
		m(&d)
		if err := validateSocialDisk(d); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v, want ErrInvalid", name, err)
		}
	}
}

func TestSocialStateValidation(t *testing.T) {
	me, p, q := rpID(1), rpID(2), rpID(3)
	valid := func() SocialState {
		return SocialState{AccountID: me, Label: "me", Friends: []Contact{{p, "p"}}, Incoming: []Contact{{q, "q"}}, Blocked: []string{rpID(4)}}
	}
	if !validSocialState(valid()) {
		t.Fatal("a consistent state refused")
	}
	mut := map[string]func(*SocialState){
		"bad own id":            func(s *SocialState) { s.AccountID = "x" },
		"empty own label":       func(s *SocialState) { s.Label = "" },
		"contact bad id":        func(s *SocialState) { s.Friends[0].AccountID = "x" },
		"contact is me":         func(s *SocialState) { s.Friends[0].AccountID = me },
		"contact label control": func(s *SocialState) { s.Friends[0].Label = "a\x07" },
		"contact in two lists":  func(s *SocialState) { s.Outgoing = []Contact{{p, "p"}} },
		"contact listed twice":  func(s *SocialState) { s.Friends = append(s.Friends, s.Friends[0]) },
		"blocked bad id":        func(s *SocialState) { s.Blocked = []string{"x"} },
		"blocked is me":         func(s *SocialState) { s.Blocked = []string{me} },
		"blocked and a friend":  func(s *SocialState) { s.Blocked = []string{p} },
		"blocked twice":         func(s *SocialState) { s.Blocked = []string{rpID(4), rpID(4)} },
		"too many friends": func(s *SocialState) {
			s.Friends = nil
			for i := 0; i <= MaxContacts; i++ {
				s.Friends = append(s.Friends, Contact{rpID(byte(10 + i)), "f"})
			}
		},
		"too many blocked": func(s *SocialState) {
			s.Blocked = nil
			for i := 0; i <= MaxContacts; i++ {
				s.Blocked = append(s.Blocked, rpID(byte(100+i)))
			}
		},
	}
	for name, m := range mut {
		s := valid()
		m(&s)
		if validSocialState(s) {
			t.Errorf("%s: accepted", name)
		}
	}
}
