package framework

import (
	"fmt"
	"reflect"
	"testing"
)

func contacts(n int) []Contact {
	out := make([]Contact, n)
	for i := range out {
		out[i] = Contact{AccountID: fmt.Sprintf("acct-%03d", i), Label: fmt.Sprintf("friend %d", i)}
	}
	return out
}

func blocks(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("blocked-%03d", i)
	}
	return out
}

// A full list (MaxContacts) must not reach a title with a smaller array: A4O and Nexus read 50 friends, FFA and ACiT 100, DLHD and
// RC3 256; the block lists are 50, 50 and 256.
func TestClampForCutsAFullListToEachTitlesArray(t *testing.T) {
	full := SocialState{AccountID: "me", Friends: contacts(MaxContacts), Blocked: blocks(MaxContacts)}
	for _, tc := range []struct {
		name         string
		l            TitleLimits
		friends, blk int
		cut          bool
	}{
		{"50 and 50", TitleLimits{50, 50}, 50, 50, true},
		{"100 and 50", TitleLimits{100, 50}, 64, 50, true},
		{"256 and 256", TitleLimits{256, 256}, 64, 64, false},
		{"safe default", SafeTitleLimits, 50, 50, true},
		{"nothing", TitleLimits{0, 0}, 0, 0, true},
		{"negative is nothing", TitleLimits{-5, -1}, 0, 0, true},
		{"exactly the list", TitleLimits{64, 64}, 64, 64, false},
		{"one short", TitleLimits{63, 64}, 63, 64, true},
	} {
		got, cut := full.ClampFor(tc.l)
		if len(got.Friends) != tc.friends || len(got.Blocked) != tc.blk || cut != tc.cut {
			t.Errorf("%s: %d friends, %d blocked, cut %v; want %d, %d, %v", tc.name, len(got.Friends), len(got.Blocked), cut, tc.friends, tc.blk, tc.cut)
		}
	}
}

func TestClampForKeepsTheFirstEntriesAndLeavesTheInputAlone(t *testing.T) {
	in := SocialState{AccountID: "me", Label: "L", Revision: 7, Friends: contacts(60), Incoming: contacts(3), Outgoing: contacts(2), Blocked: blocks(60)}
	before := SocialState{AccountID: "me", Label: "L", Revision: 7, Friends: contacts(60), Incoming: contacts(3), Outgoing: contacts(2), Blocked: blocks(60)}
	got, cut := in.ClampFor(SafeTitleLimits)
	if !cut || !reflect.DeepEqual(got.Friends, contacts(50)) || !reflect.DeepEqual(got.Blocked, blocks(50)) {
		t.Fatalf("not the first 50: %d friends, %d blocked, cut %v", len(got.Friends), len(got.Blocked), cut)
	}
	if got.AccountID != "me" || got.Label != "L" || got.Revision != 7 || len(got.Incoming) != 3 || len(got.Outgoing) != 2 {
		t.Fatalf("other fields changed: %+v", got)
	}
	if !reflect.DeepEqual(in, before) {
		t.Fatal("the input was changed")
	}
	got.Friends[0].Label, got.Incoming[0].Label, got.Blocked[0] = "x", "x", "x" // no shared backing array
	if !reflect.DeepEqual(in, before) {
		t.Fatal("the result shares a slice with the input")
	}
	again, _ := in.ClampFor(SafeTitleLimits)
	if !reflect.DeepEqual(again.Friends, contacts(50)) {
		t.Fatal("the same state gave another cut")
	}
}

func TestClampForEmptyAndNilLists(t *testing.T) {
	got, cut := SocialState{}.ClampFor(SafeTitleLimits)
	if cut || len(got.Friends) != 0 || len(got.Blocked) != 0 {
		t.Fatalf("empty state: %+v cut %v", got, cut)
	}
	// the clamp never returns more than the limit, whatever the sizes
	for n := 0; n <= MaxContacts; n++ {
		for _, lim := range []int{-1, 0, 1, 49, 50, 51, 100, 1 << 20} {
			got, _ := SocialState{Friends: contacts(n), Blocked: blocks(n)}.ClampFor(TitleLimits{lim, lim})
			if len(got.Friends) > max(lim, 0) || len(got.Blocked) > max(lim, 0) {
				t.Fatalf("%d entries, limit %d: kept %d and %d", n, lim, len(got.Friends), len(got.Blocked))
			}
		}
	}
}

// The safe default must be no larger than the limit of any title read so far, or it would not be safe.
func TestSafeTitleLimitsIsTheSmallestKnown(t *testing.T) {
	known := []TitleLimits{{50, 50}, {50, 50}, {100, 50}, {100, 0}, {256, 256}}
	for _, k := range known {
		if SafeTitleLimits.Friends > k.Friends || (k.Blocked > 0 && SafeTitleLimits.Blocked > k.Blocked) {
			t.Errorf("safe default %+v is over %+v", SafeTitleLimits, k)
		}
	}
	if SafeTitleLimits.Friends >= MaxContacts || SafeTitleLimits.Blocked >= MaxContacts {
		t.Error("the safe default does not cut a full list")
	}
}
