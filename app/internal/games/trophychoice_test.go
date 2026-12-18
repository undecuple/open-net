package games

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestTrophyChoicesRoundTripAndStrict(t *testing.T) {
	path := filepath.Join(t.TempDir(), TrophyFileName)
	c := TrophyChoices{"Alice's game": "sample.List-1"}
	if err := SaveTrophyChoices(path, c); err != nil {
		t.Fatal(err)
	}
	got, err := LoadTrophyChoices(path)
	if err != nil || !reflect.DeepEqual(got, c) {
		t.Fatalf("round trip: %v, %v", got, err)
	}
	if got, err := LoadTrophyChoices(filepath.Join(t.TempDir(), "missing.json")); err != nil || len(got) != 0 {
		t.Fatalf("a missing file: %v, %v", got, err)
	}
	for name, in := range map[string]string{
		"version":  `{"version":2,"trophy_lists":{}}`,
		"unknown":  `{"version":1,"trophy_lists":{},"x":1}`,
		"trailing": `{"version":1,"trophy_lists":{}} {}`,
		"bad id":   `{"version":1,"trophy_lists":{"A":"bad id"}}`,
		"long id":  `{"version":1,"trophy_lists":{"A":"` + strings.Repeat("a", MaxTrophyIDBytes+1) + `"}}`,
		"bad name": `{"version":1,"trophy_lists":{"a\nb":"x"}}`,
	} {
		if _, err := ParseTrophyChoices(strings.NewReader(in)); err == nil {
			t.Errorf("%s: accepted %s", name, in)
		}
	}
}

func TestTrophyChoicesFollowTheList(t *testing.T) {
	var l List
	for _, n := range []string{"One", "Two"} {
		if err := l.Add(Entry{Name: n, Server: "h:1"}); err != nil {
			t.Fatal(err)
		}
	}
	c := TrophyChoices{}.Choose(&l, "", "One", "list.a").Choose(&l, "", "Two", "list.b")
	if len(c) != 2 || c["One"] != "list.a" || c["Two"] != "list.b" {
		t.Fatalf("choices %v", c)
	}
	if c = c.Choose(&l, "", "Two", ""); len(c) != 1 || c["One"] != "list.a" {
		t.Fatalf("clearing: %v", c)
	}
	if c = c.Choose(&l, "", "Missing", "list.c"); len(c) != 1 {
		t.Fatalf("a choice for a game not in the list was kept: %v", c)
	}
	e := l.Entries[l.Index("One")]
	e.Name = "Renamed"
	if err := l.Replace("One", e); err != nil {
		t.Fatal(err)
	}
	if got := c.Current(&l); len(got) != 0 {
		t.Fatalf("a choice for a renamed game still counts: %v", got)
	}
	if c = c.Choose(&l, "One", "Renamed", "list.a"); len(c) != 1 || c["Renamed"] != "list.a" {
		t.Fatalf("rename: %v", c)
	}
}
