# Two-player match worksheet

Use this optional worksheet for a game that sends UDP datagrams through open-net. It checks whether
six reported matches are ready for human review. The [title test levels](../docs/title-requests.md#what-tested-means)
still require a maintainer to review actual client evidence.

## Prepare a private working copy

Agree on one title, mode, platform, matching port build, adapter and server revision. Use two consenting
players on separate networks. Explain that the operator and peers may see addresses even when relaying.
Agree how to stop, what to record and when to delete the notes. Keep names, addresses, room codes,
credentials, game files and raw logs out of the worksheet and out of the repository.

From the checkout root, copy the [blank sheet](pilot-runs.csv) to a new private directory outside the checkout.
Use Python 3 and its standard library. The [checker](../tools/check_pilot.py) reads only that CSV.

```sh
mkdir -m 700 ../match-01
cp lab/pilot-runs.csv ../match-01/runs.csv
python3 tools/check_pilot.py ../match-01/runs.csv
```

## Run three direct matches and three automatic fallbacks

1. Assign the same players the labels A and B throughout. Start each attempt with a fresh invite.
   Swap hosts for the second attempt on each route. Use the port's normal compatibility checks.
2. Record both client policies and the path each client actually used throughout play. For fallback,
   use a controlled network where the direct path is unavailable and both clients stay in automatic mode.
   Forced relay and a server advertising relay support cannot establish automatic fallback.
3. Read the isolated server's private [metrics](../docs/api.md#metrics) before the attempt and after
   cleanup, allowing the one-second snapshot to refresh. Record the changes in
   `open_net_relay_datagrams_total` and `open_net_relay_bytes_total`. The byte counter includes streams.
   Mark `isolated_counters` as `no` if the server restarted, another session or stream contributed,
   or either reading was unavailable. Leave unknown deltas blank.
4. Time invite submission to both players reaching the roster. Complete the match and compare the
   results on both machines. Time cleanup from the second departure until the room is gone.
   Keep every unsuccessful attempt. Append retries in order, such as `direct-4`.

## Fill in each row

Keep all 13 starting rows. Enter `unrun` with no observations, `blocked` if play could not start,
`fail` for an unsuccessful attempt or `pass` for observed success. Use a short category for
`failure_reason` on failed and blocked rows. Record forced or mixed routes as failures of the requested
route. Make a fresh sheet when the pair, platform, mode, build or server changes.

| Fields | Conditions for a direct or fallback pass |
| --- | --- |
| `title_id`, `mode`, `platform`, `build_a`, `build_b`, `server_revision`, `pair_id` | Repeat the same combination. Use the actual title ID (up to 12 characters), exact matching build IDs and an anonymous pair label. Use short labels starting with an ASCII letter or digit, then letters, digits, dots, hyphens, underscores or plus signs, at most 80 characters. |
| `host`, `networks_distinct`, `operators_independent` | A or B. Two separate networks and two independent players, both flags `yes`. |
| `setup_help`, `manual_forwarding`, `router_changes`, `vpn_required` | All `no`. Record automatic mapping separately as `yes`, `no` or `unknown`. |
| `policy_a`, `policy_b`, `route_a`, `route_b`, counter deltas | Direct requires `auto` or `direct` policies, two `direct` paths and two zero deltas. Fallback requires two `auto` policies, two `relay` paths and two positive deltas. Both require `isolated_counters=yes`. |
| `match_completed`, `final_result_agrees`, `desync_count`, `stalls` | Both flags `yes`, zero reported desyncs and a known stall count. Record all counts as nonnegative whole numbers. |
| `join_seconds`, `cleanup_seconds` | At most 60 and 30 seconds respectively. Use nonnegative numbers with up to six decimal places. |
| `redacted_evidence` | A unique reference label per attempt, with the same character rules as the build. Keep the sanitized evidence separately. |

Leave unsupported private relay cases unrun. Review the remaining failure and recovery cases separately.
Optional `peer_endpoint_seen` and `direct_peer_attempts` observations cannot establish address protection.

## Check the record

```sh
python3 tools/check_pilot.py ../match-01/runs.csv > ../match-01/summary.md
python3 tools/check_pilot.py --require-ready ../match-01/runs.csv
```

Normal mode prints a Markdown summary even for incomplete data. Both modes exit 2 for a malformed
worksheet. Strict mode also exits 1 for any incomplete, blocked, failed or inconsistent direct or
fallback attempt, including retries. Exit 0 in strict mode covers only the direct and fallback records.

**STOP** at the top of the summary means a manual check failed, even if strict mode exits 0 or a
retry passed. Halt the affected trial, withhold its claims and report the failure privately. Review
all manual cases separately, including blocked and unrun cases. Confirm the date, revisions,
per-player observations and failures before reporting what worked. A new build needs its own evidence.
