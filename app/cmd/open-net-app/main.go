// open-net-app: the desktop app for players and hosts of an open-net server. With
// no arguments it opens a private local browser interface. The advanced terminal
// interface is available through tui; check and version also remain available.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/term"

	"github.com/undecuple/open-net/app/internal/addlink"
	"github.com/undecuple/open-net/app/internal/client"
	"github.com/undecuple/open-net/app/internal/config"
	"github.com/undecuple/open-net/app/internal/desktop"
	"github.com/undecuple/open-net/app/internal/host"
	"github.com/undecuple/open-net/app/internal/tui"
)

var version = "0.18.1"

// checkTitle is the communication ID check uses: no real title has it, so the
// check never sees or touches a game's rooms.
const checkTitle = "OPENNET-PING"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// isTerminal reports whether stdin and stdout are both a terminal; tests replace it.
var isTerminal = func() bool { return term.IsTerminal(os.Stdin.Fd()) && term.IsTerminal(os.Stdout.Fd()) }

// startTUI runs the terminal UI; tests replace it.
var startTUI = runTUI

// launchDesktop opens a Linux desktop terminal; tests replace it.
var launchDesktop = desktop.Launch

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || len(args) == 1 && args[0] == "--" {
		return startUI(nil, stdout, stderr)
	}
	// An open-net:// link as the only argument is what a desktop link handler passes (Exec=open-net-app %u on Linux).
	if len(args) == 1 && addlink.IsLink(args[0]) {
		return openURL(args[0], stdout, stderr)
	}
	if len(args) == 1 && args[0] == "tui" {
		if !isTerminal() {
			if err := launchDesktop(); err != nil {
				fmt.Fprintln(stderr, "open-net-app: not a terminal:", err)
				return 2
			}
			return 0
		}
		return startTUI(stderr)
	}
	switch args[0] {
	case "ui":
		return startUI(args[1:], stdout, stderr)
	case "host":
		return runHost(args[1:], stdout, stderr)
	case "profile", "trophies", "friends", "account-relay":
		return runFramework(args, stdout, stderr)
	case "--profile-dir":
		return runProfileTUI(args, stderr)
	case "--no-tui", "-no-tui":
		fmt.Fprintln(stderr, "open-net-app: the terminal UI is off (--no-tui); use open-net-app check HOST:PORT or open-net-app version")
		return 2
	case "open-url":
		if len(args) != 2 {
			fmt.Fprintln(stderr, "open-net-app open-url: want one open-net://add or open-net://join link")
			return 2
		}
		return openURL(args[1], stdout, stderr)
	case "version":
		fmt.Fprintln(stdout, "open-net-app", version)
		return 0
	case "check":
		return check(args[1:], stdout, stderr)
	case "invite":
		return invite(args[1:], stdout, stderr)
	case "help", "-h", "-help", "--help":
		usage(stdout)
		return 0
	}
	fmt.Fprintf(stderr, "open-net-app: unknown command %q\n", args[0])
	usage(stderr)
	return 2
}

func usage(w io.Writer) {
	fmt.Fprint(w, `usage:
  open-net-app [ui] [--browser]                open the app: in open-net-window when it is beside this program, else in your browser
  open-net-app tui                             open the advanced terminal interface
  open-net-app ui --no-open --url-file FILE     write a private one-use launch link
  open-net-app host serve [--listen IP:PORT]     explicitly run the owned server component
  open-net-app open-url open-net://add?server=HOST[&port=PORT][&name=LABEL]
                                             open the app with the Add server form filled in; nothing is saved
                                             and the link's server is not contacted until you press Add server
                                             (the link alone works too)
  open-net-app open-url open-net://join?server=HOST[:PORT]&title=TITLEID&room=ROOMID
                                             open Play with that server, title ID and room preselected; nothing
                                             is saved and the link's server is not contacted until you press a
                                             button, and no game is started
  open-net-app --no-tui                        do not start it: print a note and exit 2
  open-net-app invite [-port N] [-name LABEL] [-qr|-svg] HOST
                                             print the open-net://add link to give friends (address, port and label
                                             only, no pass or key); -qr adds a QR code as terminal text, -svg prints
                                             the QR code as an SVG instead; nothing is contacted or saved
  open-net-app check [-timeout 5s] HOST:PORT   connect, say HELLO and report what the server answers
  open-net-app version                         print the version
  open-net-app --profile-dir DIR               open local Profile, Trophies and Friends screens
  open-net-app profile create|show|export|restore|serve --dir DIR [OPTIONS]
  open-net-app trophies install|show --dir DIR [--input CATALOG]
  open-net-app friends register|list|request|accept|decline|cancel|remove|block|unblock --dir DIR --relay HTTPS_ORIGIN [--ca-file FILE] [--id PUBLIC_ID]
  open-net-app account-relay serve --state DIR --allow PUBLIC_IDS --tls-cert FILE --tls-key FILE [--listen HOST:PORT]
  open-net-app account-relay revoke --state DIR --id PUBLIC_ID  (stop the companion first)
`)
}

// openURL checks an open-net:// link and opens the app (or the one already running) with its Add server form filled in
// (open-net://add) or with a server, title ID and room preselected on Play (open-net://join). Any other link is refused: the
// app opens with a fixed note saying a link was refused, nothing was saved and no server named in it was contacted,
// because a desktop link handler has no terminal to show the reason in. The link's text never reaches the page; the
// reason goes to standard error only.
func openURL(link string, stdout, stderr io.Writer) int {
	var args []string
	var err error
	if addlink.Action(link) == "join" {
		var join addlink.Join
		if join, err = addlink.ParseJoin(link); err == nil {
			args = []string{"--join-link", join.Link()}
		}
	} else {
		var offer addlink.Offer
		if offer, err = addlink.Parse(link); err == nil {
			args = []string{"--add-link", offer.Link()}
		}
	}
	if err != nil {
		fmt.Fprintln(stderr, "open-net-app: this link was ignored:", err)
		startUI([]string{"--link-refused"}, stdout, stderr)
		return 2
	}
	return startUI(args, stdout, stderr)
}

// runTUI loads the settings file (none yet means the first-run chooser) and runs the UI until it quits.
func runTUI(stderr io.Writer) int {
	path, err := config.Path()
	if err != nil {
		fmt.Fprintln(stderr, "open-net-app:", err)
		return 1
	}
	f, err := config.Load(path)
	first := errors.Is(err, os.ErrNotExist)
	if err != nil && !first {
		fmt.Fprintln(stderr, "open-net-app:", err)
		return 1
	}
	_, noColor := os.LookupEnv("NO_COLOR")
	profileDir, _ := defaultProfileDir()
	session := tui.NewProfileSession(profileDir)
	defer session.Close()
	manager := host.New("")
	defer manager.Close()
	m := tui.New(tui.Options{Path: path, File: f, FirstRun: first, NoColor: noColor, ProfileDir: profileDir, ProfileSession: session, Host: manager, SocialOrigin: f.SocialOrigin, SocialCAFile: f.SocialCAFile})
	if _, err := tea.NewProgram(m).Run(); err != nil {
		fmt.Fprintln(stderr, "open-net-app:", err)
		return 1
	}
	return 0
}

func check(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	fs.SetOutput(stderr)
	timeout := fs.Duration("timeout", 5*time.Second, "give up after this long")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(stderr, "open-net-app check: want one HOST:PORT")
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	if err := checkServer(ctx, fs.Arg(0), stdout); err != nil {
		fmt.Fprintln(stdout, "FAIL", err)
		return 1
	}
	fmt.Fprintln(stdout, "OK")
	return 0
}

// checkServer dials addr, says HELLO under a throwaway name and times one
// more request. It uses the game protocol only, never the HTTP status page.
func checkServer(ctx context.Context, addr string, out io.Writer) error {
	start := time.Now()
	c, err := client.Dial(ctx, addr)
	if err != nil {
		return err
	}
	defer c.Close()
	fmt.Fprintf(out, "connect   %s in %s\n", addr, ms(time.Since(start)))

	name, err := throwawayName()
	if err != nil {
		return err
	}
	start = time.Now()
	ack, err := c.Hello(ctx, client.Hello{CommID: checkTitle, OnlineID: name})
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "hello     accepted as %s in %s; the server sees this machine as %s\n", name, ms(time.Since(start)), ack.PublicIP)
	fmt.Fprintf(out, "features  relay %s, invite-only rooms %s (flags 0x%02X)\n", onOff(ack.Relay()), onOff(ack.RoomCodes()), ack.Flags)
	fmt.Fprintln(out, "version   not reported: the protocol has no version message")

	start = time.Now()
	if _, err := c.SearchRooms(ctx, 0, 1); err != nil {
		return err
	}
	fmt.Fprintf(out, "rtt       %s (one SEARCH_ROOMS request)\n", ms(time.Since(start)))
	if err := c.Close(); err != nil && !errors.Is(err, client.ErrClosed) {
		return fmt.Errorf("close: %w", err)
	}
	return nil
}

// throwawayName is "check-" and 10 random hex digits: 16 bytes, the online ID limit.
func throwawayName() (string, error) {
	var b [5]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("random name: %w", err)
	}
	return "check-" + hex.EncodeToString(b[:]), nil
}

func ms(d time.Duration) string { return fmt.Sprintf("%.1f ms", float64(d.Microseconds())/1000) }

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}
