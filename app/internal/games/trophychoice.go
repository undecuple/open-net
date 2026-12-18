package games

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// TrophyFileName is the file, beside the game list, that remembers which trophy list a game page shows when no approved
// list has the game's title ID. It is kept apart from games.json on purpose: games.json is read strictly, so a new field
// there would make older app builds refuse the whole game list. Older builds never open this file. It only picks what the
// page displays: it never changes the title ID sent to a game or server, and it holds no program or confirmation.
const TrophyFileName = "games-trophies.json"

// trophyVersion is the version of the trophy-choice file format.
const trophyVersion = 1

// MaxTrophyIDBytes is the longest trophy list (catalog) ID a choice may name.
const MaxTrophyIDBytes = 64

// maxTrophyBytes is the largest trophy-choice file the app reads: MaxEntries records of the longest escaped name and ID
// fit with room to spare.
const maxTrophyBytes = 64 << 10

// TrophyChoices maps a saved game's name to the catalog ID of the trophy list chosen for it.
type TrophyChoices map[string]string

type trophyFormat struct {
	Version int               `json:"version"`
	Lists   map[string]string `json:"trophy_lists"`
}

// TrophyPathFor returns where the trophy-choice file lives for a settings file path: beside it, like the game list.
func TrophyPathFor(settingsPath string) string {
	return filepath.Join(filepath.Dir(settingsPath), TrophyFileName)
}

// ValidTrophyID reports a catalog ID a choice may name: 1 to MaxTrophyIDBytes letters, digits, dots, - and _. Catalog IDs
// may be mixed case and hold dots, unlike a title communication ID.
func ValidTrophyID(id string) bool {
	if id == "" || len(id) > MaxTrophyIDBytes {
		return false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.') {
			return false
		}
	}
	return true
}

// ParseTrophyChoices reads a trophy-choice file: version 1, known fields only, at most MaxEntries records of a valid game
// name and catalog ID, at most maxTrophyBytes bytes, and nothing after the JSON value. A record may name a game that is no
// longer in the list; Current skips it.
func ParseTrophyChoices(r io.Reader) (TrophyChoices, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxTrophyBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxTrophyBytes {
		return nil, fmt.Errorf("the trophy-choice file is larger than %d KiB", maxTrophyBytes>>10)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var f trophyFormat
	if err := dec.Decode(&f); err != nil {
		return nil, fmt.Errorf("the trophy-choice file is not valid: %w", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("the trophy-choice file has data after its end")
	}
	if f.Version != trophyVersion {
		return nil, fmt.Errorf("the trophy-choice file has version %d; this app reads version %d", f.Version, trophyVersion)
	}
	if len(f.Lists) > MaxEntries {
		return nil, fmt.Errorf("the trophy-choice file holds more than %d games", MaxEntries)
	}
	c := TrophyChoices{}
	for n, id := range f.Lists {
		if !validName(n) || !ValidTrophyID(id) {
			return nil, errors.New("the trophy-choice file has an invalid game name or trophy list ID")
		}
		c[n] = id
	}
	return c, nil
}

// LoadTrophyChoices reads the trophy-choice file at path. A missing file is an empty record.
func LoadTrophyChoices(path string) (TrophyChoices, error) {
	fh, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return TrophyChoices{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer fh.Close()
	c, err := ParseTrophyChoices(fh)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return c, nil
}

// SaveTrophyChoices writes the record to path the way Save writes the game list: mode 0600, by atomic replacement.
func SaveTrophyChoices(path string, c TrophyChoices) error {
	lists := map[string]string(c)
	if lists == nil {
		lists = map[string]string{}
	}
	b, err := json.MarshalIndent(trophyFormat{Version: trophyVersion, Lists: lists}, "", "  ")
	if err != nil {
		return err
	}
	return writeFile(path, append(b, '\n'), "trophy-choice file")
}

// Current is the records whose game is still in l.
func (c TrophyChoices) Current(l *List) TrophyChoices {
	out := TrophyChoices{}
	for n, id := range c {
		if l.Index(n) >= 0 {
			out[n] = id
		}
	}
	return out
}

// Choose returns the records that still fit l, with the record of from (the game an edit replaced, or one removed) dropped
// and name set to id, or cleared when id is "". l is the list after the change.
func (c TrophyChoices) Choose(l *List, from, name, id string) TrophyChoices {
	out := c.Current(l)
	delete(out, from)
	delete(out, name)
	if id != "" && l.Index(name) >= 0 {
		out[name] = id
	}
	return out
}
