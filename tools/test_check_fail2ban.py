"""Fail-closed checker tests; actual regex-engine coverage is check_fail2ban.py."""
import json
import contextlib
import io
from pathlib import Path
import sys
import tempfile
import unittest

from tools import check_fail2ban as check


class Fail2banCheckerTests(unittest.TestCase):
    def test_missing_skipped_or_failed_required_go_test_is_rejected(self):
        base = {"Package": check.PACKAGE, "Test": check.TEST}
        check.require_fixture_pass(json.dumps(dict(base, Action="pass")))
        # Each case names its own rule; a JSON error is a ValueError too and must not count.
        for events, message in (([], "was not executed successfully"),
                                ([dict(base, Action="skip")], "did not pass"),
                                ([dict(base, Action="fail")], "did not pass"),
                                ([dict(base, Test="DifferentTest", Action="pass")], "was not executed successfully"),
                                ([dict(base, Action="pass"), dict(base, Action="skip")], "did not pass")):
            with self.subTest(events=events), self.assertRaisesRegex(ValueError, message):
                check.require_fixture_pass("\n".join(map(json.dumps, events)))

    @staticmethod
    def dump(action=None, backend="systemd"):
        commands = [["add", "open-net-status", backend]]
        for suffix in (["usedns", "no"], ["addjournalmatch", "_SYSTEMD_UNIT=open-net.service"],
                       ["maxretry", 10], ["findtime", "10m"], ["bantime", "10m"],
                       ["addignoreip", "127.0.0.1/8", "::1"], ["datepattern", "{NONE}"]):
            commands.append(["set", "open-net-status", *suffix])
        values = {"type": "multiport", "port": "36101", "protocol": "tcp", "name": "open-net-status",
                  "chain_hook": "input", "actionstart": "nft add rule tcp dport 36101"}
        values.update(action or {})
        commands.append(["set", "open-net-status", "addaction", "nftables"])
        commands.append(["multi-set", "open-net-status", "action", "nftables", list(values.items())])
        return "\n".join(map(repr, commands))

    def test_shipped_jail_cannot_be_enabled_and_dump_cannot_select_another_backend(self):
        self.assertEqual(check.validate_dump("['set', 'loglevel', 'INFO']", False), {})
        with self.assertRaisesRegex(ValueError, "remain disabled"):
            check.validate_dump(self.dump(), False)
        with self.assertRaisesRegex(ValueError, "backend"):
            check.validate_dump(self.dump(backend="polling"), True)

    def test_native_resolved_action_must_select_status_port_and_protocol(self):
        self.assertEqual(check.validate_dump(self.dump(), True)["port"], "36101")
        scope = "not limited to direct-host TCP 36101"
        for change, message in (({"port": "ssh"}, scope), ({"port": "36100"}, scope), ({"protocol": "udp"}, scope),
                                ({"type": "allports"}, scope), ({"chain_hook": "forward"}, scope),
                                ({"actionstart": "nft add rule udp dport 36100"}, "status-only scope")):
            with self.subTest(change=change), self.assertRaisesRegex(ValueError, message):
                check.validate_dump(self.dump(change), True)

    def test_logged_commands_fail_and_keep_output_instead_of_silently_passing(self):
        with tempfile.TemporaryDirectory() as directory:
            out = Path(directory)
            with self.assertRaisesRegex(ValueError, "failed"):
                check.run_logged([sys.executable, "-c", "print('fixture'); raise SystemExit(2)"], "failure", out, 5)
            self.assertEqual((out / "failure.stdout").read_text(), "fixture\n")

    def test_extra_actions_cannot_hide_behind_the_correct_status_action(self):
        extra = ["multi-set", "open-net-status", "action", "other",
                 [("type", "allports"), ("protocol", "all")]]
        declaration = ["set", "open-net-status", "addaction", "other"]
        one = "exactly one nftables action"
        for rows, message in (([declaration, extra], one), ([extra], "missing, extra or ambiguous"),
                              ([declaration], one)):
            with self.subTest(rows=rows), self.assertRaisesRegex(ValueError, message):
                check.validate_dump(self.dump() + "\n" + "\n".join(map(repr, rows)), True)

    def test_output_directory_cannot_replace_or_pollute_source(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            for out in (root, root / "new-output"):
                errors = io.StringIO()
                with self.subTest(out=out):
                    with contextlib.redirect_stderr(errors), self.assertRaises(SystemExit) as stopped:
                        check.main(["--root", str(root), "--out", str(out)])
                    self.assertEqual(stopped.exception.code, 2)
                    self.assertIn("--out must be fresh and outside the source checkout", errors.getvalue())
                    self.assertFalse((root / "new-output").exists())


if __name__ == "__main__":
    unittest.main()
