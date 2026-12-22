#!/usr/bin/env python3
"""The NAT lab's probe pacing scenario (lab/README.md, "Probe pacing").

Records how the pair and room kits pace their UDP PROBEs to the server, and checks that against the baseline below:

    python3 lab/pacing.py                      # every scenario, the kits as they are, checked against BASELINE
    python3 lab/pacing.py deadline loss3       # some of them
    python3 lab/pacing.py --compare            # the same, then again with a jittered schedule, side by side
    python3 lab/pacing.py --compare --jitter 0.25 --seed 7

It builds the server and lab/pacing.c (the real kits, linked with a shim that loses chosen probes) in a temporary folder,
starts the server on 127.0.0.1 and runs each scenario once. No Docker, no root and no network beyond loopback. For
--compare it also builds a copy of the kits with their two probe timer lines rewritten (JITTER_POINTS); the files in
client/ are never changed. The exit status is 1 when a measured value is outside its baseline, and the line names it.
Linux only (the shim needs the GNU linker's --wrap).
"""

import argparse
import os
from pathlib import Path
import shutil
import socket
import statistics
import subprocess
import sys
import tempfile
import time

ROOT = Path(__file__).resolve().parent.parent
SOURCES = ("psnr.c", "psnr_peer.c", "psnr_pair.c", "psnr_room.c")
KITS = ("psnr_pair.c", "psnr_room.c")
SCENARIOS = ("deadline", "loss3", "refresh", "cone", "symmetric", "burst")
KIT_PLAYERS = {0: "pair", 1: "room"}   # deadline, loss3 and refresh: player 0 is a pair host, player 1 a room host
BURST_WINDOW_MS = 20
BURST_FROM_MS = 1000                   # the players start together; count bunching from the fifth retry on
SCENARIO_LIMIT_S = 90

# The kits' two probe timers and what the jittered copy calls instead (lab/pacing.c defines both functions). Each must
# appear exactly once in each kit, or the comparison would not be of the same code.
JITTER_POINTS = (
    ("next_probe = now + PROBE_RETRY_MS;", "next_probe = now + lab_setup_ms(PROBE_RETRY_MS);"),
    ("next_probe = now + PROBE_EVERY_MS;", "next_probe = now + lab_refresh_ms(PROBE_EVERY_MS);"),
)
JITTER_HEADER = "#include <stdint.h>\nuint64_t lab_setup_ms(uint64_t base);\nuint64_t lab_refresh_ms(uint64_t base);\n"

# The current pacing (client/psnr_pair.c and client/psnr_room.c: PROBE_RETRY_MS 250, PHASE_WAIT_MS 5000,
# PROBE_EVERY_MS 15000). The ranges leave room for the kits' 10 ms step and a loaded machine, and no more.
BASELINE = {
    "pair.setup.interval_ms": (240, 275),
    "room.setup.interval_ms": (240, 275),
    "pair.setup.probes": (19, 21),
    "room.setup.probes": (19, 21),
    "pair.setup.deadline_ms": (4900, 5300),
    "room.setup.deadline_ms": (4900, 5300),
    "pair.loss3.first_reply_ms": (720, 900),
    "room.loss3.first_reply_ms": (720, 900),
    "pair.refresh.interval_ms": (14900, 15300),
    "room.refresh.interval_ms": (14900, 15300),
    "cone.path": "direct",
    "symmetric.path": "relay",
}


class LabError(Exception):
    pass


# ---- reading and measuring ----------------------------------------------------------------------------------------------

def parse(text):
    """The harness's "ev T PLAYER KIND [DETAIL]" lines as (t, player, kind, detail) tuples."""
    events = []
    for line in text.splitlines():
        parts = line.split(" ", 4)
        if len(parts) >= 4 and parts[0] == "ev":
            events.append((int(parts[1]), int(parts[2]), parts[3], parts[4] if len(parts) > 4 else ""))
    return events


def times(events, player, kind):
    return [t for t, p, k, _ in events if p == player and k == kind]


def gaps(ts):
    return [b - a for a, b in zip(ts, ts[1:])]


def median(values):
    return round(statistics.median(values)) if values else None


def peak(ts, window):
    """The most events in any window of `window` ms."""
    ts, best, lo = sorted(ts), 0, 0
    for hi, t in enumerate(ts):
        while t - ts[lo] >= window:
            lo += 1
        best = max(best, hi - lo + 1)
    return best


def measure(scenario, events):
    """The named numbers of one scenario run."""
    out = {}
    if scenario in ("deadline", "loss3", "refresh"):
        for player, kit in KIT_PLAYERS.items():
            probes = times(events, player, "probe")
            replies = times(events, player, "reply")
            failed = times(events, player, "failed")
            first = probes[0] if probes else None
            if scenario == "deadline":
                g = gaps(probes)
                out[kit + ".setup.interval_ms"] = median(g)
                out[kit + ".setup.interval_min_ms"] = min(g) if g else None
                out[kit + ".setup.interval_max_ms"] = max(g) if g else None
                out[kit + ".setup.probes"] = len(probes)
                out[kit + ".setup.deadline_ms"] = failed[0] - first if failed and first is not None else None
            elif scenario == "loss3":
                reply = replies[0] if replies else None
                out[kit + ".loss3.first_reply_ms"] = reply - first if reply is not None and first is not None else None
                out[kit + ".loss3.probes_to_reply"] = len([t for t in probes if reply is not None and t <= reply])
            else:
                reply = replies[0] if replies else None
                after = [t for t in probes if reply is not None and t > reply]
                g = gaps(after)
                out[kit + ".refresh.first_after_reply_ms"] = after[0] - reply if after else None
                out[kit + ".refresh.interval_ms"] = median(g)
                out[kit + ".refresh.max_gap_ms"] = max(g) if g else None
                # one keep-alive lost: the router sees nothing for two intervals
                out[kit + ".refresh.gap_one_lost_ms"] = max(a + b for a, b in zip(g, g[1:])) if len(g) > 1 else None
    elif scenario in ("cone", "symmetric"):
        starts = {p: t for t, p, k, _ in events if k == "start"}
        ready = {p: (t, d) for t, p, k, d in events if k == "ready"}
        firsts = [times(events, p, "reply")[0] - starts[p] for p in starts if times(events, p, "reply")]
        out[scenario + ".first_reply_ms"] = max(firsts) if len(firsts) == len(starts) and starts else None
        if len(ready) == len(starts) == 2:
            out[scenario + ".ready_ms"] = max(t for t, _ in ready.values()) - max(starts.values())
            paths = {d for _, d in ready.values()}
            out[scenario + ".path"] = paths.pop() if len(paths) == 1 else "mixed"
        else:
            out[scenario + ".ready_ms"] = None
            out[scenario + ".path"] = "none"
    elif scenario == "burst":
        probes = [t for t, _, k, _ in events if k == "probe"]
        out["burst.players"] = len({p for _, p, k, _ in events if k == "start"})
        out["burst.probes"] = len(probes)
        out["burst.peak_%dms" % BURST_WINDOW_MS] = peak([t for t in probes if t >= BURST_FROM_MS], BURST_WINDOW_MS)
    return out


def check(measured):
    """Lines naming every baseline value that is missing or outside its range; empty when all hold."""
    failures = []
    for name, want in BASELINE.items():
        if name not in measured:
            continue
        got = measured[name]
        if isinstance(want, tuple):
            ok = got is not None and want[0] <= got <= want[1]
            shown = "%s-%s" % want
        else:
            ok, shown = got == want, want
        if not ok:
            failures.append("FAIL %s: measured %s, baseline %s" % (name, got, shown))
    return failures


# ---- building and running -----------------------------------------------------------------------------------------------

def jitter_copy(text, kit):
    """A kit's source with the probe timers swapped for the jittered ones."""
    for old, new in JITTER_POINTS:
        n = text.count(old)
        if n != 1:
            raise LabError("jitter points: %r appears %d times in client/%s, not once" % (old, n, kit))
        text = text.replace(old, new)
    return text


def clean_env():
    return {k: v for k, v in os.environ.items() if not k.startswith(("OPEN_NET_", "RE_PSN_", "PSNR_"))}


def build_harness(work, jitter):
    src = work / ("src-jitter" if jitter else "src-fixed")
    (src / "client").mkdir(parents=True)
    (src / "lab").mkdir()
    for f in (ROOT / "client").iterdir():
        if f.is_file() and f.suffix in (".c", ".h"):
            text = f.read_text()
            if jitter and f.name in KITS:
                text = jitter_copy(text, f.name)
            (src / "client" / f.name).write_text(text)
    shutil.copy(ROOT / "lab" / "pacing.c", src / "lab" / "pacing.c")
    exe = work / ("pacing-jitter" if jitter else "pacing-fixed")
    cmd = [os.environ.get("CC", "cc"), "-std=gnu11", "-Wall", "-Wextra", "-O2", "-pthread",
           "-Wl,--wrap=sendto", "-Wl,--wrap=recvfrom"]
    if jitter:
        (src / "lab_jitter.h").write_text(JITTER_HEADER)
        cmd += ["-include", str(src / "lab_jitter.h")]
    cmd += [str(src / "lab" / "pacing.c")] + [str(src / "client" / s) for s in SOURCES] + ["-o", str(exe)]
    r = subprocess.run(cmd, capture_output=True, text=True)
    if r.returncode != 0:
        raise LabError("building lab/pacing.c failed:\n" + r.stderr)
    return exe


def free_port():
    """A port free for both TCP and UDP on 127.0.0.1."""
    for _ in range(50):
        with socket.socket() as t:
            t.bind(("127.0.0.1", 0))
            port = t.getsockname()[1]
            with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as u:
                try:
                    u.bind(("127.0.0.1", port))
                except OSError:
                    continue
            return port
    raise LabError("no free loopback port")


def start_server(work):
    exe = work / "open-net-server"
    r = subprocess.run(["go", "build", "-o", str(exe), "./server"], cwd=ROOT, env=clean_env(),
                       capture_output=True, text=True)
    if r.returncode != 0:
        raise LabError("building the server failed:\n" + r.stderr)
    port = free_port()
    log = open(work / "server.log", "w")
    proc = subprocess.Popen([str(exe), "-addr", "127.0.0.1:%d" % port, "-relay"], env=clean_env(),
                            stdout=log, stderr=subprocess.STDOUT)
    deadline = time.monotonic() + 15
    while time.monotonic() < deadline:
        if proc.poll() is not None:
            raise LabError("the server stopped at start; see its log")
        try:
            socket.create_connection(("127.0.0.1", port), timeout=0.2).close()
            return proc, port
        except OSError:
            time.sleep(0.05)
    proc.terminate()
    raise LabError("the server did not start listening within 15 s")


def run(exe, port, scenario, jitter=0.0, seed=0):
    r = subprocess.run([str(exe), str(port), scenario, "%g" % jitter, str(seed)], capture_output=True, text=True,
                       timeout=SCENARIO_LIMIT_S)
    if r.returncode != 0:
        raise LabError("pacing %s exited %d:\n%s" % (scenario, r.returncode, r.stderr))
    return measure(scenario, parse(r.stdout))


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    ap.add_argument("scenarios", nargs="*", metavar="SCENARIO", help="any of: " + ", ".join(SCENARIOS))
    ap.add_argument("--compare", action="store_true", help="also run a jittered copy of the kits")
    ap.add_argument("--jitter", type=float, default=0.25, help="setup retries vary by +-this fraction, keep-alives by "
                    "+0 to +this (default 0.25)")
    ap.add_argument("--seed", type=int, default=1, help="seed of the jittered timers (default 1)")
    args = ap.parse_args(argv)
    chosen = args.scenarios or list(SCENARIOS)
    unknown = [s for s in chosen if s not in SCENARIOS]
    if unknown:
        ap.error("unknown scenario: " + ", ".join(unknown))
    if not 0 <= args.jitter < 1:
        ap.error("--jitter must be at least 0 and below 1")
    work = Path(tempfile.mkdtemp(prefix="open-net-pacing-"))
    server = None
    try:
        fixed_exe = build_harness(work, False)
        jitter_exe = build_harness(work, True) if args.compare else None
        server, port = start_server(work)
        fixed, jittered = {}, {}
        for s in chosen:
            fixed.update(run(fixed_exe, port, s))
            if jitter_exe:
                jittered.update(run(jitter_exe, port, s, args.jitter, args.seed))
    except (LabError, subprocess.TimeoutExpired) as e:
        print("error: %s" % e, file=sys.stderr)
        return 2
    finally:
        if server:
            server.terminate()
            try:
                server.wait(timeout=10)
            except subprocess.TimeoutExpired:
                server.kill()
        shutil.rmtree(work, ignore_errors=True)
    width = max(len(k) for k in fixed)
    if jitter_exe:
        print("%-*s  %10s  %10s" % (width, "measure", "fixed", "jitter %g" % args.jitter))
        for k in fixed:
            print("%-*s  %10s  %10s" % (width, k, fixed[k], jittered.get(k)))
    else:
        for k, v in fixed.items():
            want = BASELINE.get(k)
            shown = "" if want is None else "  (baseline %s)" % ("%s-%s" % want if isinstance(want, tuple) else want)
            print("%-*s  %10s%s" % (width, k, v, shown))
    failures = check(fixed)
    for line in failures:
        print(line)
    print("pacing: %s against the baseline" % ("FAIL" if failures else "ok"))
    return 1 if failures else 0


if __name__ == "__main__":
    sys.exit(main())
