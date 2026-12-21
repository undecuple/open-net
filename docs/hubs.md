# One community, many games

**Design proposal.** Nothing on this page is built. Federation would be opt-in for every host and every hub.

Players should be able to find their group in one place, even when the games they play use different console environments. A port developer should be able to connect a new game to an existing community. A host should be able to run the games their players care about without giving up control of the server.

## What works today

The main game protocol offers rooms, matchmaking, leaderboards and optional relay traffic. The [xlive listener](xlive.md) registers and finds sessions for compatible Xbox 360 ports. The game handles its own traffic on that path. [Medius profiles](medius-scope.md) remain research. Start with the [integration guide](integrating.md) before promising support for a game.

The desktop app can [save and check individual servers](servers.md). Operators can choose to publish a public room feed. The app has no federated directory. No title gains cross-play just because two versions are listed together.

For an existing community, [add a server](servers.md) using the game address the operator provides.
The optional `/api/rooms` feed publishes public-room member names. A proposal for shared listings should
let operators choose what gets redistributed and let players see which host supplied each listing.

## How a shared browser could work

1. **Pick a home.** A new player could start at the project's website, [open-net.undecuple.com](https://open-net.undecuple.com/), choose a community hub or add a server by address. The project's own game server, `play.undecuple.com:36100`, is a server like any other: players connect their game to it, not to the website. “Project hub” identifies a service run by the open-net maintainers. It carries no console-vendor affiliation.
2. **Choose a game.** Select your port, build and mode once. Show compatible sessions first. When a listing cannot be joined, explain the missing adapter, incompatible build, unavailable relay or stale listing.
3. **Check the host.** Each listing names the operator, rules, supported transport and what the host can see. An independently hosted game remains under that operator’s rules.
4. **Join at the source.** Request a fresh result from the host. The host checks access, capacity and compatibility before admitting a player. The discovery hub stays outside the game data path unless it also operates the chosen game or relay service.

A hub is a place to browse communities. A server runs sessions. A relay forwards supported game traffic. These roles can run together or separately. A private group can continue using one server directly. Turning off a directory should leave saved servers usable.

## What hubs would share

Hosts choose which public listings to publish. Hubs choose which sources to follow. Each listing carries the source, a listing ID, a title and adapter, build compatibility, mode, region, available seats, transport and expiry. Keep native game session IDs and invite grants at the source. Exclude private rooms, player rosters, addresses, friend graphs, credentials and chat. A host should be able to withdraw a listing quickly.

Hosts publish nothing unless they opt in. A host could preview the summary, choose the receiving hubs and withdraw it, and an
invite-only room never enters a public feed. The existing `/api/rooms` feed is not such a summary: it names room members, so a
hub would not mirror it.

Start by sharing listings only. Accounts, bans, friends, scoreboards and moderation stay with their operators. Publish support for a new environment only when a named adapter and a reproducible title test justify it. The [roadmap](../ROADMAP.md) and [feature list](features.md) distinguish proposals from implemented features.

## How hubs could trust and expire listings

- **Configured sources only.** A hub would read only the sources its operator configured, and bind each listing to that
  source. A listing could not call itself official: the label would come from the project's own list of reviewed operators.
- **No crawling.** Start with direct subscriptions and at most one agreed step of republication. A hub would drop duplicate
  listings (same source and listing ID), honour a withdrawal, and expire a listing that is not renewed.
- **Join at the source.** A listing grants no access. Before a player joins, the app would ask the source again, show who runs
  the server and how traffic would travel, and let the source check access, capacity and build. A listing never starts a
  program or carries a credential.

```mermaid
flowchart TD
  A["Community server A"] -->|"selected listings"| P["Project hub"]
  B["Community server B"] -->|"selected listings"| P
  B -->|"agreed feed"| A
  P -->|"browse"| C["Player"]
  A -->|"direct subscription"| C
  C -->|"review and join"| G["Chosen game server"]
```

If the project hub goes away, direct subscriptions and saved servers keep working; a room on a server that goes down still
ends, and no session moves between hosts. A first pilot could use a project hub and two independent communities with one
integrated game, and test a hub outage, the same room ID at two sources, a host opting out, a last-seat race and a build
mismatch, before any of this is offered to players.
