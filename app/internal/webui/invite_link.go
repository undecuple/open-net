package webui

import (
	"errors"
	"net"
	"strconv"
	"strings"

	"github.com/undecuple/open-net/app/internal/addlink"
	"github.com/undecuple/open-net/app/internal/qr"
)

// InviteLink is what the Host page shows for "Invite link": the open-net://add link for the running owned host, and a QR
// code of it as an SVG document. The link has the server's address, its port and an optional label, and nothing else; it
// carries no token, key or pass. QR is empty, with QRError saying why, when the link is too long for the encoder.
type InviteLink struct {
	Link    string `json:"link"`
	Server  string `json:"server"`
	QR      string `json:"qr,omitempty"`
	QRError string `json:"qr_error,omitempty"`
}

// isPort reports whether s is written as a port number, right or wrong.
func isPort(s string) bool { return s != "" && strings.Trim(s, "0123456789") == "" }

// buildInviteLink makes the invite for one address of the running host. address is a host name or IP address, optionally
// with the host's own port (a row of the address list is host:port); the port is always the one the host listens on,
// taken from bind, so a different one is refused. The app contacts nothing and reads no interface here.
func buildInviteLink(bind, address, label string) (InviteLink, error) {
	_, portText, err := net.SplitHostPort(bind)
	if err != nil {
		return InviteLink{}, errors.New("The listen address is not host:port")
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		return InviteLink{}, errors.New("The listen address is not host:port")
	}
	if loopbackBind(bind) {
		return InviteLink{}, errors.New("Your server listens only on this computer, so friends cannot reach it. Stop it and choose another listen address first.")
	}
	host := strings.TrimSpace(address)
	if h, p, err := net.SplitHostPort(host); err == nil && isPort(p) { // not the "//" of a pasted URL
		if p != portText {
			return InviteLink{}, errors.New("An invite uses the host's own port, " + portText + ". Leave the port out.")
		}
		host = h
	}
	if host == "" {
		return InviteLink{}, errors.New("Type the name or address friends will use.")
	}
	link, err := addlink.Invite(host, port, label)
	if err != nil {
		return InviteLink{}, errors.New("No invite link can be made: " + err.Error())
	}
	offer, err := addlink.VerifyInvite(link)
	if err != nil {
		return InviteLink{}, errors.New("No invite link can be made: " + err.Error())
	}
	out := InviteLink{Link: link, Server: offer.Server}
	code, err := qr.EncodeBest([]byte(link))
	if err != nil {
		out.QRError = "This link is too long for a QR code. Copy the link instead, or use a shorter label."
		return out, nil
	}
	out.QR = code.SVG("QR code of the invite link")
	return out, nil
}
