package main

// Development titles: the reserved prefix DEVL, then five digits and _00, the shape of an NP communication ID
// (DEVL00001_00). A game under development uses one so it needs no title request. A normal server refuses them unless
// -dev-titles is set; `open-net dev` sets it. See docs/dev-server.md.

import "strings"

// devTitlePrefix is the reserved start of every development title.
const devTitlePrefix = "DEVL"

// hasDevPrefix reports whether commID is in the reserved space, well formed or not.
func hasDevPrefix(commID string) bool { return strings.HasPrefix(commID, devTitlePrefix) }

// isDevTitle reports whether commID is a well-formed development title: DEVL, five ASCII digits and _00.
func isDevTitle(commID string) bool {
	if len(commID) != 12 || !hasDevPrefix(commID) || commID[9:] != "_00" {
		return false
	}
	for i := 4; i < 9; i++ {
		if commID[i] < '0' || commID[i] > '9' {
			return false
		}
	}
	return true
}

// titleAllowed reports whether a HELLO may use commID on this server. A title outside the reserved prefix always may. One
// inside it needs -dev-titles and the exact shape, so a typo such as DEVL1 is refused rather than invented.
func (s *Server) titleAllowed(commID string) bool {
	if !hasDevPrefix(commID) {
		return true
	}
	return s.devTitles && isDevTitle(commID)
}
