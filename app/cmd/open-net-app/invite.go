package main

import (
	"flag"
	"fmt"
	"io"
	"net"
	"strings"

	"github.com/undecuple/open-net/app/internal/addlink"
	"github.com/undecuple/open-net/app/internal/qr"
)

// invite prints the open-net://add link for a server the person hosts: its address and port, and an optional label, and
// nothing else (no pass, key or token). With -qr it also prints a QR code of the link as terminal text, and with -svg it
// prints the QR code as an SVG document instead. Nothing is contacted or saved.
func invite(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("invite", flag.ContinueOnError)
	fs.SetOutput(stderr)
	port := fs.Int("port", addlink.DefaultPort, "the server's game port")
	name := fs.String("name", "", "a label for the server (optional, at most 64 characters)")
	showQR := fs.Bool("qr", false, "also print a QR code of the link as terminal text (black on white colour codes)")
	svg := fs.Bool("svg", false, "print the QR code as an SVG document instead of the link")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 || strings.TrimSpace(fs.Arg(0)) == "" || *showQR && *svg {
		fmt.Fprintln(stderr, "open-net-app invite: want one HOST (a name or IP address that other computers can reach) and at most one of -qr and -svg")
		return 2
	}
	if h, p, err := net.SplitHostPort(fs.Arg(0)); err == nil && h != "" && p != "" && strings.Trim(p, "0123456789") == "" {
		fmt.Fprintln(stderr, "open-net-app invite: give the port with -port, not in HOST")
		return 2
	}
	link, err := addlink.Invite(fs.Arg(0), *port, *name)
	if err != nil {
		fmt.Fprintln(stderr, "open-net-app invite:", err)
		return 1
	}
	if !*svg {
		fmt.Fprintln(stdout, link)
	}
	if *showQR || *svg {
		code, err := qr.EncodeBest([]byte(link))
		if err != nil {
			fmt.Fprintln(stderr, "open-net-app invite: no QR code can be made:", err)
			return 1
		}
		if *svg {
			fmt.Fprintln(stdout, code.SVG("QR code of the invite link"))
		} else {
			fmt.Fprint(stdout, code.Text())
		}
	}
	return 0
}
