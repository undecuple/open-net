package framework

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Tests for how a profile is created and opened from a folder: what Create and Open refuse, and which profile files and
// folders they will not trust. The profile holds the account's signing seed, so each refusal here protects it.

func skipOnWindows(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("folder permissions and links are checked on Unix")
	}
}

func TestCreateRefusesBadLabels(t *testing.T) {
	for name, label := range map[string]string{
		"empty":           "",
		"too long":        strings.Repeat("x", 129),
		"control char":    "a\x07b",
		"newline":         "a\nb",
		"invalid UTF-8":   "a\xffb",
		"an escape":       "\x1b[2J",
		"a NUL":           "a\x00b",
		"a line break":    "a\u0085b", // a C1 control
		"only a tab":      "\t",
		"a long NUL tail": strings.Repeat("x", 127) + "\x00",
	} {
		dir := privateTempDir(t)
		s, err := Create(dir, label)
		if s != nil {
			s.Close()
		}
		if !errors.Is(err, ErrInvalid) {
			t.Fatalf("%s: got %v, want ErrInvalid", name, err)
		}
		if entries, _ := os.ReadDir(dir); len(entries) != 0 {
			t.Fatalf("%s: a refused label left %d files", name, len(entries))
		}
	}
	// the longest label is fine
	s, err := Create(privateTempDir(t), strings.Repeat("é", 64)) // 128 bytes
	if err != nil {
		t.Fatalf("128-byte label: %v", err)
	}
	s.Close()
}

func TestCreateNeverReplacesAProfile(t *testing.T) {
	dir := privateTempDir(t)
	s, err := Create(dir, "first")
	if err != nil {
		t.Fatal(err)
	}
	id := s.View().AccountID
	s.Close()
	before, err := os.ReadFile(filepath.Join(dir, "profile.json"))
	if err != nil {
		t.Fatal(err)
	}
	if again, err := Create(dir, "second"); !errors.Is(err, ErrExists) || again != nil {
		t.Fatalf("second Create: got %v, want ErrExists", err)
	}
	after, _ := os.ReadFile(filepath.Join(dir, "profile.json"))
	if !bytes.Equal(before, after) {
		t.Fatal("the refused Create changed the profile")
	}
	// the lock was let go: the profile still opens
	o, err := Open(dir)
	if err != nil {
		t.Fatalf("Open after the refused Create: %v", err)
	}
	defer o.Close()
	if o.View().AccountID != id {
		t.Fatal("another account after the refused Create")
	}
}

func TestCreateRefusesAnyThingAtTheProfilePath(t *testing.T) {
	skipOnWindows(t)
	for name, make := range map[string]func(path string) error{
		"a dangling link": func(p string) error { return os.Symlink(filepath.Join(filepath.Dir(p), "nowhere"), p) },
		"a directory":     func(p string) error { return os.Mkdir(p, 0700) },
		"an empty file":   func(p string) error { return os.WriteFile(p, nil, 0600) },
	} {
		dir := privateTempDir(t)
		if err := make(filepath.Join(dir, "profile.json")); err != nil {
			t.Fatal(err)
		}
		if s, err := Create(dir, "x"); !errors.Is(err, ErrExists) || s != nil {
			t.Fatalf("%s: got %v, want ErrExists", name, err)
		}
	}
}

func TestProfileFolderMustBePrivate(t *testing.T) {
	skipOnWindows(t)
	root := t.TempDir()
	open := filepath.Join(root, "open")
	if err := os.Mkdir(open, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(open, 0755); err != nil {
		t.Fatal(err)
	}
	if s, err := Create(open, "x"); !errors.Is(err, ErrInvalid) || s != nil {
		t.Fatalf("Create in a world-readable folder: got %v, want ErrInvalid", err)
	}
	if _, err := Open(open); !errors.Is(err, ErrInvalid) {
		t.Fatalf("Open in a world-readable folder: got %v, want ErrInvalid", err)
	}
	if err := os.Chmod(open, 0750); err != nil { // group access is no better
		t.Fatal(err)
	}
	if _, err := Open(open); !errors.Is(err, ErrInvalid) {
		t.Fatalf("Open in a group-readable folder: got %v, want ErrInvalid", err)
	}
	if st, _ := os.Stat(open); st.Mode().Perm() != 0750 {
		t.Fatalf("the folder's mode was changed to %v", st.Mode().Perm())
	}
	// a link to a private folder is not followed
	real := privateTempDir(t)
	link := filepath.Join(root, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if s, err := Create(link, "x"); !errors.Is(err, ErrInvalid) || s != nil {
		t.Fatalf("Create through a link: got %v, want ErrInvalid", err)
	}
	if entries, _ := os.ReadDir(real); len(entries) != 0 {
		t.Fatalf("a refused Create wrote %d files through the link", len(entries))
	}
	// a file where the folder should be
	file := filepath.Join(root, "file")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if s, err := Create(file, "x"); err == nil || s != nil {
		t.Fatal("Create in a file")
	}
}

func TestLockFileMustBeAFile(t *testing.T) {
	skipOnWindows(t)
	for name, make := range map[string]func(path string) error{
		"a directory": func(p string) error { return os.Mkdir(p, 0700) },
		"a link":      func(p string) error { return os.Symlink(filepath.Join(filepath.Dir(p), "elsewhere"), p) },
	} {
		dir := privateTempDir(t)
		if err := make(filepath.Join(dir, "profile.lock")); err != nil {
			t.Fatal(err)
		}
		if s, err := Create(dir, "x"); !errors.Is(err, ErrInvalid) || s != nil {
			t.Fatalf("%s: Create got %v, want ErrInvalid", name, err)
		}
		if _, err := os.Lstat(filepath.Join(dir, "elsewhere")); err == nil {
			t.Fatalf("%s: the lock was opened through a link", name)
		}
	}
}

func TestOpenRefusesWhatIsNotAGoodProfile(t *testing.T) {
	skipOnWindows(t)
	good := fixtureStore(t, "Synthetic open player")
	goodBytes, err := os.ReadFile(filepath.Join(good.dir, "profile.json"))
	if err != nil {
		t.Fatal(err)
	}
	put := func(dir string, b []byte) {
		if err := os.WriteFile(filepath.Join(dir, "profile.json"), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for name, setup := range map[string]struct {
		want error
		fn   func(dir string)
	}{
		"no profile":    {ErrNotFound, func(dir string) {}},
		"an empty file": {ErrInvalid, func(dir string) { put(dir, nil) }},
		"not JSON":      {ErrInvalid, func(dir string) { put(dir, []byte("not json")) }},
		"trailing text": {ErrInvalid, func(dir string) { put(dir, append(append([]byte{}, goodBytes...), []byte(" {}")...)) }},
		"an unknown field": {ErrInvalid, func(dir string) {
			put(dir, bytes.Replace(goodBytes, []byte(`"version"`), []byte(`"extra":1,"version"`), 1))
		}},
		"a changed seed": {ErrInvalid, func(dir string) { put(dir, bytes.Replace(goodBytes, []byte(`"seed":"`), []byte(`"seed":"AAAA`), 1)) }},
		"version 2":      {ErrInvalid, func(dir string) { put(dir, bytes.Replace(goodBytes, []byte(`"version":1`), []byte(`"version":2`), 1)) }},
		"over the size limit": {ErrInvalid, func(dir string) {
			put(dir, append(append([]byte{}, goodBytes...), bytes.Repeat([]byte(" "), MaxStateBytes)...))
		}},
		"a directory": {ErrInvalid, func(dir string) { os.Mkdir(filepath.Join(dir, "profile.json"), 0700) }},
		"a link to a good profile": {ErrInvalid, func(dir string) {
			os.Symlink(filepath.Join(good.dir, "profile.json"), filepath.Join(dir, "profile.json"))
		}},
	} {
		dir := privateTempDir(t)
		setup.fn(dir)
		s, err := Open(dir)
		if s != nil {
			s.Close()
		}
		if !errors.Is(err, setup.want) {
			t.Fatalf("%s: Open got %v, want %v", name, err, setup.want)
		}
		if _, err := Read(dir); !errors.Is(err, setup.want) {
			t.Fatalf("%s: Read got %v, want %v", name, err, setup.want)
		}
		// a refused Open lets the lock go
		if setup.want != ErrNotFound {
			if err := os.RemoveAll(filepath.Join(dir, "profile.json")); err != nil {
				t.Fatal(err)
			}
			put(dir, goodBytes)
			o, err := Open(dir)
			if err != nil {
				t.Fatalf("%s: the lock was kept after a refused Open: %v", name, err)
			}
			o.Close()
		}
	}
}

func TestValidateProfileChecksUnlocks(t *testing.T) {
	s := fixtureStore(t, "Synthetic validate player")
	s.mu.Lock()
	base := clone(s.data)
	s.mu.Unlock()
	cat := fixtureCatalog("SYNTHETIC") // trophy ids 7 and 9
	with := func(unlocks ...Unlock) profileData {
		d := clone(base)
		d.View.Titles = []TitleView{{Catalog: cat, Unlocks: unlocks}}
		return d
	}
	ok := Unlock{TrophyID: 7, Unlocked: true, UnlockedAt: 1}
	if err := validateProfile(with(ok, Unlock{TrophyID: 9, Unlocked: true, UnlockedAt: 2})); err != nil {
		t.Fatalf("a good profile: %v", err)
	}
	for name, d := range map[string]profileData{
		"an unknown trophy":     with(Unlock{TrophyID: 8, Unlocked: true, UnlockedAt: 1}),
		"a repeated unlock":     with(ok, ok),
		"a locked entry":        with(Unlock{TrophyID: 7, Unlocked: false, UnlockedAt: 1}),
		"a zero time":           with(Unlock{TrophyID: 7, Unlocked: true, UnlockedAt: 0}),
		"a negative time":       with(Unlock{TrophyID: 7, Unlocked: true, UnlockedAt: -1}),
		"more unlocks than set": with(ok, Unlock{TrophyID: 9, Unlocked: true, UnlockedAt: 2}, Unlock{TrophyID: 9, Unlocked: true, UnlockedAt: 3}),
	} {
		if !errors.Is(validateProfile(d), ErrInvalid) {
			t.Fatalf("%s: accepted", name)
		}
	}
	dup := clone(base)
	dup.View.Titles = []TitleView{{Catalog: cat}, {Catalog: cat}}
	if !errors.Is(validateProfile(dup), ErrInvalid) {
		t.Fatal("a title twice")
	}
	long := clone(base)
	long.View.Label = strings.Repeat("x", 129)
	if !errors.Is(validateProfile(long), ErrInvalid) {
		t.Fatal("a label over 128 bytes")
	}
	many := clone(base)
	many.View.Relays = make([]RelayView, 17)
	if !errors.Is(validateProfile(many), ErrInvalid) {
		t.Fatal("17 relays")
	}
}

func TestCacheErrorUnwraps(t *testing.T) {
	cause := errors.New("disk full")
	var err error = &CacheError{Err: cause}
	if !errors.Is(err, cause) {
		t.Fatal("a CacheError hides its cause from errors.Is")
	}
	var ce *CacheError
	if !errors.As(err, &ce) || ce.Err != cause {
		t.Fatal("errors.As does not find the CacheError")
	}
	if msg := err.Error(); !strings.Contains(msg, "remote operation succeeded") || strings.Contains(msg, "disk full") {
		t.Fatalf("message %q should say the remote call worked and keep the cause out of the text", msg)
	}
}
