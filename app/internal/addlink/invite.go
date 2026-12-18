package addlink

import (
	"errors"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
)

// Invite builds the open-net://add link a server's owner gives to friends: the server's address and port, and a label
// that may be empty, and nothing else. It carries no token, key or pass: whatever a friends-only server asks of a
// player is told to that person separately, never put in a link. The host and port are checked as Parse checks them, and
// an address that other people cannot use (the unspecified address, a loopback or link-local address, "localhost") is
// refused, because a link to it would only ever reach the person who made it. The link is read back with Parse before
// it is returned, so it is always one Parse accepts.
func Invite(host string, port int, label string) (string, error) {
	h, err := Host(host)
	if err != nil {
		return "", err
	}
	if err := reachableByOthers(h); err != nil {
		return "", err
	}
	if port < 1 || port > 65535 {
		return "", errors.New("the port must be a number from 1 to 65535")
	}
	name, err := checkLabel(label, "label")
	if err != nil {
		return "", err
	}
	link := Offer{Server: net.JoinHostPort(h, strconv.Itoa(port)), Name: name}.Link()
	if _, err := VerifyInvite(link); err != nil {
		return "", err
	}
	return link, nil
}

// VerifyInvite reads an invite link and returns its offer. It accepts only an add link in the exact form Invite writes:
// the parser already refuses any setting other than server, port and name (so token=, key=, pass= and unknown keys are
// refused), and this adds that the link is in its one canonical form, so nothing hides in odd spelling.
func VerifyInvite(link string) (Offer, error) {
	o, err := Parse(link)
	if err != nil {
		return Offer{}, err
	}
	if o.Link() != link {
		return Offer{}, errors.New("the invite link is not in its normal form")
	}
	if host, _, err := net.SplitHostPort(o.Server); err != nil || reachableByOthers(host) != nil {
		return Offer{}, errors.New("the invite link names an address that only this computer can use")
	}
	return o, nil
}

// localNames are the usual hosts file names for this computer, beside "localhost" and names under ".localhost".
var localNames = []string{"localhost", "localhost.localdomain", "localhost6", "localhost6.localdomain6", "ip6-localhost", "ip6-loopback"}

var (
	thisNetwork = netip.MustParsePrefix("0.0.0.0/8")
	reservedV4  = netip.MustParsePrefix("240.0.0.0/4") // the broadcast address too
	compatV4    = netip.MustParsePrefix("::/96")       // the old IPv4-compatible form, "::127.0.0.1"
	nat64       = netip.MustParsePrefix("64:ff9b::/96")
)

// reachableByOthers refuses a host that cannot be reached from another computer. host is the normal form Host returns.
func reachableByOthers(host string) error {
	if slices.Contains(localNames, host) || strings.HasSuffix(host, ".localhost") {
		return errors.New("friends cannot reach localhost. Use an address other computers can reach.")
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return nil // a name; what it resolves to is not looked up
	}
	if nat64.Contains(ip) { // the IPv4 address it stands for is in the last four bytes
		b := ip.As16()
		ip = netip.AddrFrom4([4]byte(b[12:]))
	}
	ip = ip.Unmap()
	if ip.IsUnspecified() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsMulticast() ||
		thisNetwork.Contains(ip) || reservedV4.Contains(ip) || compatV4.Contains(ip) {
		return errors.New("friends cannot reach that address. Use one other computers can reach, not a loopback, link-local, multicast or unspecified one.")
	}
	return nil
}
