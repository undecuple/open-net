# Two players on a local server

Run these commands from the repository root in separate terminals. The sample output comes
from local tests. For an automated check, see [loopback tests](../testing.md).

## Room and direct connection

The [NAT lab player](../../lab/natcheck.c) runs the same steps a compatible game uses to
find another player and open a stream. The transcript uses an early build (0.2.0). Your version,
room IDs and timings will differ. Start the server with its default settings.

```text
$ ./open-net
time=2026-11-06T01:44:42.396Z level=INFO msg=storage backend=memory
time=2026-11-06T01:44:42.396Z level=INFO msg=started version=0.2.0 clients=[::]:36100 udp=[::]:36100 relay=false
```

The status page is off by default. The rest comes from a second run of the same build, started as
`./open-net -v -http 127.0.0.1:36101` (debug log, status page on).

Build the test player and let alice host a room in one terminal.

```text
$ gcc -std=gnu11 -o natcheck client/psnr.c lab/natcheck.c
$ ./natcheck 127.0.0.1 alice host 3658
alice: P2P socket seen at 127.0.0.1:3658
alice: the other player is at 127.0.0.1:3659
PASS alice: "PONG bob" direct
PASS alice: stream direct, got "ACK from bob"
```

Captured from a local run on loopback: in a second terminal, while alice waits, the status page shows her room; then bob joins.

```text
$ curl -s http://127.0.0.1:36101/api/stats
{"uptime":"2s","clients":1,"connections_total":1,"rooms":[{"id":1,"title":"NPWR00001_00","members":["alice"],"max":2,"age":"1s"}],"unlisted_rooms":0,"boards":[]}
$ ./natcheck 127.0.0.1 bob join 3659
bob: P2P socket seen at 127.0.0.1:3659
bob: the other player is at 127.0.0.1:3658
PASS bob: "PONG alice" direct
PASS bob: stream direct, got "SETUP from alice"
```

## C client test

Captured from a local run on loopback: the C client's own test (`client/test_psnr.c`: HELLO, a room joined by a second client,
a room message, a score), then the leaderboard it left on the status page.

```text
$ gcc -std=gnu11 -o test_psnr client/psnr.c client/test_psnr.c
$ ./test_psnr 127.0.0.1 36100
test_psnr: all passed
$ curl -s http://127.0.0.1:36101/api/stats
{"uptime":"6s","clients":0,"connections_total":4,"rooms":[],"unlisted_rooms":0,"boards":[{"title":"NPWR00001_00","board":1,"entries":1,"leader":"alice","best":100}]}
```

## Status page

With `-http 127.0.0.1:36101`, http://127.0.0.1:36101/ shows a read-only status page. **Overview** shows both tables.
Rooms and Leaderboards open either table separately. The screenshot below shows an earlier layout. The player `alice` hosts a room and leads with 100 points.
The screenshot comes from a loopback server and protocol clients ([tools/art/capture-status.sh](../../tools/art/capture-status.sh) can capture another; it shows fixed example
times, so two runs give the same image).
System/Light/Dark, text size, spacing and custom colours are [browser-local appearance settings](../running.md#status-page-appearance).
Routers and the relay are tested in Docker by the
[NAT lab](../../lab/README.md).

![Terminal-style server status in dark mode: alice's room and her leaderboard score of 100, shown together in Overview](../status.png)

"connections total" counts every connection since the server started, including the ones the C client's test suite makes
on purpose to be refused, so it is higher than the one player shown. The room ID, alice's tag, the uptime, the round trips
and the times are fixed example values (tools/art/pin.mjs), so the screenshot comes out the same on every capture.
