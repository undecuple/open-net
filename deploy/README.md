# Deployment examples

Example files for running open-net as a service and behind a reverse proxy: a settings file, a systemd unit, and Traefik,
nginx, HAProxy and Caddy configs. They are text files; nothing here runs by itself. The release archives carry this folder as
`examples/` (the `caddy/` example is in v0.4.0 and later; archives up to v0.3.0 do not contain it). The full text is [docs/running.md](../docs/running.md) in the repository.

## Contents

- [The files](#the-files)
- [Which file to use](#which-file-to-use)
- [Behind a reverse proxy](#behind-a-reverse-proxy)
- [Ports](#ports)

## The files

| File | What it is |
|---|---|
| `open-net.env.example` | Every setting, commented, with its default, as `OPEN_NET_*` variables (the old `PSNR_*` names still work and are listed at the end). Copy it to `open-net.env` and edit; keep it private. |
| `open-net.service` | A systemd unit (Linux) for `/usr/local/bin/open-net`. It reads `/etc/psnr/psnr.env`, then `/etc/re-psn/re-psn.env`, then `/etc/open-net/open-net.env` (all optional; a later file wins), keeps the state directory `/var/lib/psnr` (a score file goes there: `OPEN_NET_DB=file:/var/lib/psnr/scores.json`), and allows 16384 open files (`LimitNOFILE`; raise it if you raise `OPEN_NET_MAX_CONNS` above 8000). |
| `traefik/` | Traefik, a TCP router with PROXY protocol v2. Tested with Traefik 3.1 under Podman. |
| `nginx/psnr.conf` | nginx `stream` with PROXY protocol v1. Checked on loopback. |
| `haproxy/haproxy.cfg` | HAProxy with `send-proxy-v2`. Checked on loopback. |
| [`caddy/`](caddy/README.md) | Stock Caddy 2 for the HTTP status page only, bound to loopback; game TCP and UDP stay direct. Validated and checked on loopback. |
| [`fail2ban/`](../docs/fail2ban.md) | Disabled journal/filter example for refused HTTP status tokens, with an offline checker. Host firewall/jail behavior is unverified; game TCP/UDP is outside its scope. |

## Which file to use

Start from the settings file, then add the unit and a proxy config only if you need them:

```mermaid
flowchart TD
  start["Copy open-net.env.example to open-net.env and edit it"] --> how{"How does open-net run?"}
  how -- "Linux with systemd" --> unit["open-net.service<br/>settings in /etc/open-net/open-net.env"]
  how -- "In a container" --> docker["--env-file open-net.env<br/>(docker/README.md)"]
  how -- "By hand, or on Windows" --> hand["Set the variables, then run open-net"]
  unit --> proxy{"A reverse proxy in front of the game port?"}
  docker --> proxy
  hand --> proxy
  proxy -- "No" --> direct["Publish TCP and UDP 36100 to open-net"]
  proxy -- "Traefik" --> traefik["traefik/traefik.yml and traefik/dynamic.yml (tested)"]
  proxy -- "nginx" --> nginx["nginx/psnr.conf (loopback)"]
  proxy -- "HAProxy" --> haproxy["haproxy/haproxy.cfg (loopback)"]
  traefik --> settings["Set OPEN_NET_TRUSTED_PROXIES and OPEN_NET_PROXY_PROTOCOL=true<br/>publish UDP 36100 straight to the host"]
  nginx --> settings
  haproxy --> settings
```

## Behind a reverse proxy

**What was checked on 18 December 2026.** The [tested source](https://github.com/undecuple/open-net/commit/5f069438a802d46eef4c4873eaf40808564cfb06)
ran on Linux amd64. Each example used a fresh server and a loopback-only frontend.

| Proxy | Local setup | Result |
|---|---|---|
| nginx 1.26.3 | Load the stream module and include the example at top level. Restrict `listen` to `127.0.0.1:36100` for this test. | `nginx -t` passed. The server received the original client address via PROXY v1. |
| HAProxy 3.0.11 | Validate the supplied config with `haproxy -c -f deploy/haproxy/haproxy.cfg`. For the run, restrict `bind` to `127.0.0.1:36100`. | Validation passed. The server received the original client address via PROXY v2. |
| Caddy 2.6.2 | Validate the supplied [Caddyfile](caddy/Caddyfile). Test its status route with a temporary token. | Both health and stats refused an anonymous request and accepted the bearer token. See [Caddy checks](caddy/README.md#validate-and-run-on-your-host). |

For the TCP checks, the backend listened on `127.0.0.1:36200` with `-proxy-protocol` and
`-trusted-proxies 127.0.0.1/32`. The Python client connected through each frontend from a second loopback address.
HELLO_ACK returned that client address, and GET_CAPS and CREATE_ROOM succeeded. The published examples still
bind the game port on all interfaces. Review firewall rules before using them. These tests did not
exercise internet routing, TLS, UDP forwarding, HAProxy health checks or a live firewall.

For the Traefik, nginx and HAProxy game TCP examples, set these on open-net. The
[Caddy HTTP-only example](caddy/README.md) uses different settings: game traffic stays direct and PROXY protocol stays off.

| Setting | Value |
|---|---|
| `OPEN_NET_TRUSTED_PROXIES` | Only your own proxies. `0.0.0.0/0` trusts everyone. |
| `OPEN_NET_PROXY_PROTOCOL` | `true` |
| `OPEN_NET_TCP_ADDR` | `127.0.0.1:36200` in the proxy examples |
| `OPEN_NET_HTTP` | `127.0.0.1:36201` in the proxy examples |

> [!WARNING]
> UDP is not proxied: publish it straight to the host. open-net checks that a UDP probe comes from the player's TCP address,
> so UDP must reach it with the player's own address (docs/running.md, "UDP source address").

In the proxy examples the proxy owns 36100 (TCP game) and 36101 (status page), and open-net listens behind it on
`127.0.0.1:36200` and `127.0.0.1:36201`. This is the Traefik example; the nginx example has its status page block commented
out (listening on 8080), and the HAProxy example passes the game port only:

```mermaid
flowchart LR
  player["player"]
  admin["status page client"]
  subgraph host["the server host"]
    proxy["reverse proxy<br/>:36100 game, :36101 status page"]
    tcp["open-net game TCP<br/>127.0.0.1:36200"]
    http["open-net status page<br/>127.0.0.1:36201"]
    udp["open-net UDP<br/>:36100"]
  end
  player -- "TCP 36100" --> proxy
  proxy -- "TCP with a PROXY protocol header" --> tcp
  admin -- "HTTP 36101" --> proxy
  proxy -- "HTTP with forwarded headers" --> http
  player -. "UDP 36100, published directly" .-> udp
```

## Ports

Ports in the game TCP proxy examples are the defaults below. Caddy's status-only example binds `127.0.0.1:36101`,
forwards to `127.0.0.1:36201`, and leaves game TCP and UDP directly on open-net's `:36100`.

| Port | Protocol | Who listens |
|---|---|---|
| 36100 | TCP | the proxy (game), passed to open-net on `127.0.0.1:36200` |
| 36100 | UDP | open-net, published directly |
| 36101 | TCP | the proxy (status page), passed to open-net on `127.0.0.1:36201` |

> [!NOTE]
> If you change a port, change the firewall too.
