# Servers you can try

Looking for the project test server? Read the [joining instructions and rules](https://open-net.undecuple.com/)
for the game address. A website and a game server can use different addresses. The [proposed hub](hubs.md)
would help players find compatible sessions across communities.

There are no community listings on this page yet. You can always ask a friend for a server address and port.
Operators can [submit an entry](#add-or-update-a-listing). The app never downloads this list.
Each operator sets the rules and may require a sign-in pass.

## Add a server in the app

1. Choose **+ Add server** in the [sidebar](client-ui.md#sidebar). Older builds have **Saved servers** on Play.
2. Enter a **Name** and paste the address and port into **Game server (host and port)**. Use **Status page (optional)**
   only if the host supplied a separate status URL.
3. Choose **Check without saving** for a one-time check. To keep the entry, select **Add server**.
   You can run **Check server** again from the saved server’s page.
4. To play, open **Games that use this server** and select a game. Review its address before choosing
   **Play**. A server check confirms reachability. The game handles the room connection.

If the entry has a status URL over HTTPS (plain HTTP works only for an address on your local network), you can check
**Show this server's rooms** when you add or edit the entry. The app then reads the server's public rooms feed, which
lists the online IDs of players in public rooms. The box starts unchecked and the
choice is yours.

## A link that fills in Add server

Operators can put a link on their website that opens the open-net app with **Add server** filled in:

```text
open-net://add?server=play.example.org&port=36100&name=Example%20server
```

| Setting | Meaning |
|---|---|
| `server` | Required. A host name (letters, digits, dots and hyphens, ending in a label that starts with a letter) or an IPv4 or IPv6 address, with no port in it. |
| `port` | Optional, 1 to 65535. Leave it out for 36100. |
| `name` | Optional, up to 64 printable characters, percent-encoded. Without it the app uses the host. |

Use exactly these names, each once, and nothing else: the app refuses any link with another action, setting, path or
fragment, and opens with a note that the link was refused. The link fills in the form only. The player still presses **Add server**, and can then check the server. A status
URL is never taken from a link: players add one by hand if you give it to them. Players need the app installed with its link
handler ([Add-server links](../app/README.md#add-server-links)); give the plain address too for everyone else.

### Make the link and a QR code for your own server

If you host with the app, the Host page does it for you. While your host is running, the **What to give friends** panel
has an **Invite link** button on each address and an **Invite link and QR code** box where you can type the name or
address friends will use (a DNS name or your public IP address; the app cannot find it for you) and an optional label.
**Make invite link** shows the link, a **Copy invite link** button and a QR code that a phone camera can read to open
the same link. The port is always your host's own port.

From a terminal, without the web page:

```sh
open-net-app invite -name "Friends" play.example.org        # prints the link
open-net-app invite -port 36105 -qr play.example.org        # the link and a QR code as terminal text
open-net-app invite -svg play.example.org > invite.svg      # the QR code as an SVG file
```

The packaged Windows app opens no console, so there these commands may print nothing you can see. Use the Host page on
Windows, or [a console build](../app/README.md).

What the link holds: your server's address, its port and the label, and nothing else. It never carries a token, key or
pass, and the app refuses to make or read an add link with any other setting. An address that only your own computer can
use (`localhost`, `127.x`, `::1`, `0.0.0.0`, a link-local address) is refused, because the link would be useless to
friends. The Host page also refuses to make a link while your server listens only on this computer. A private-network address works only for people on the same network or VPN.

If your server is friends-only, give people the pass separately (a message, a call); the link only gets them to the
server. A link that carried the pass would let in anyone who sees the link, a chat history or a photo of the QR code.

The QR code is a version 1 to 7 byte-mode symbol at error correction level M (up to 122 bytes of link), or at level L (up
to 154 bytes) for a longer link. Letters outside plain English take 6 to 12 bytes each in a link, so a long label in
another alphabet, or a long host name with a long label, can pass that. Such a link gets its text but no QR code, with a
plain message; a shorter label helps. The QR encoder is checked by an independent reader written in its tests, and the ZBar decoder has read invite links
from it. No phone camera has been tried, so scan it once yourself before you print or post it.

## A link that opens a room

A room list on your website can give each room a Join link:

```text
open-net://join?server=play.example.org:36100&title=NPWR00860_00&room=42
```

| Setting | Meaning |
|---|---|
| `server` | Required. `HOST` or `HOST:PORT`, with the host rules above; an IPv6 address with a port goes in brackets. No port means 36100. |
| `title` | Required. The room's title communication ID: 1 to 12 letters, digits, `-` or `_`. Play passes a title to a game only in the form 4 capital letters, 5 digits, `_` and 2 digits (such as `NPWR00860_00`). |
| `room` | Required. Copy the decimal ID from the status page without leading zeros. Play accepts 1 to 9007199254740991. The [link parser](../app/README.md#join-links) can read larger IDs but they cannot be passed to a game. |

The link opens a matching game page or Play / connect. You can add an unknown server. Review the game and room before
you continue. Opening the link starts nothing. See [the player steps](client-ui.md#links) and the
[link format](../app/README.md#join-links). The app refuses links with extra or repeated settings or more
than 2048 bytes.

## Add or update a listing

Use one block per server with these fields.

| Field | What to write |
|---|---|
| Name | The name you give your server |
| Game server address | The address players use, in `host:port` form |
| HTTPS status URL (optional) | The URL players paste into the app so they can watch your rooms. The app reads `<URL>/api/rooms`, which answers without a token only when the server runs with `-public-rooms`. |
| Games or titles allowed | The names or title IDs you allow |
| Sign-in | `open`, `pass` (a pass is needed to connect) or `pass for relay` (anyone can play; the relay needs a pass) |
| Relay | `on` or `off` |
| Rules | A link to your rules |
| Abuse contact | How to report abuse to you |
| Region (optional) | The region the server is in |
| Date added | The date the entry was added, in `YYYY-MM-DD` form |

Add or edit only your own entry. Any status URL you list must use HTTPS and serve `<URL>/api/rooms`: turn on
`-public-rooms` and keep `-http-token` set for the rest of the status listener
([Letting players watch your rooms](operating.md#letting-players-watch-your-rooms)). Your game server
address must answer a **Check** from the app. Maintainers check entries by hand and remove ones that have not answered
for 30 days.

See [What to tell your players](public-server.md#what-to-tell-your-players) when writing your rules and connection details.
