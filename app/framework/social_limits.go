package framework

// Limits for a title that keeps the friend and block lists in fixed arrays. A title reads a friend list into an array of its own
// with no bounds check, so a longer list than the title's array writes past it. A SocialState holds up to MaxContacts (64)
// entries a list, which is more than some titles accept (50), so a list handed to a title goes through ClampFor first.

// TitleLimits are the lengths of the arrays a title reads the lists into.
type TitleLimits struct {
	Friends int // friends the title can hold
	Blocked int // block-list entries the title can hold
}

// SafeTitleLimits is the smallest of the limits of the titles read so far (50 friends and 50 blocked): what to use for a title
// whose own limits are not known. A limit of a known title goes in its profile, not here.
var SafeTitleLimits = TitleLimits{Friends: 50, Blocked: 50}

// ClampFor returns s with the friend and block lists cut to at most l.Friends and l.Blocked entries, and whether anything was
// cut. The lists are in account-ID order (SocialService sorts them), and the first entries stay, so the same state always gives the
// same cut. The incoming and outgoing request lists are not a title's lists and are copied as they are. s is not changed and the
// result shares no slice with it. A limit below 0 is 0.
func (s SocialState) ClampFor(l TitleLimits) (SocialState, bool) {
	out := s
	out.Friends = append([]Contact(nil), s.Friends...)
	out.Incoming = append([]Contact(nil), s.Incoming...)
	out.Outgoing = append([]Contact(nil), s.Outgoing...)
	out.Blocked = append([]string(nil), s.Blocked...)
	cut := false
	if n := max(l.Friends, 0); len(out.Friends) > n {
		out.Friends, cut = out.Friends[:n], true
	}
	if n := max(l.Blocked, 0); len(out.Blocked) > n {
		out.Blocked, cut = out.Blocked[:n], true
	}
	return out, cut
}
