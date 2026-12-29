"""Black-box checks for the shipped CLI. Only fixtures may receive device commands."""
import hashlib
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest


ROOT = Path(__file__).resolve().parents[1]
VERSION = (ROOT / "VERSION").read_text().strip()
CLI = ROOT / ".build/host/omcli"


class Contract(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.home = Path(tmp.name).resolve()
        self.tools = self.home / "mock tools"
        self.tools.mkdir()
        self.env = dict(HOME=str(self.home), TMPDIR=str(self.home),
                        OMCLI_USE_BUNDLED="1", PATH=f"{self.tools}:/usr/bin:/bin",
                        XDG_STATE_HOME=str(self.home / "state with spaces"))
        self.cli = self.tools / "omcli"
        shutil.copy2(CLI, self.cli)

    def command(self, *args, code=0, **settings):
        proc = subprocess.run([self.cli, *args], cwd=self.home, env={**self.env, **settings},
                              stdin=subprocess.DEVNULL, capture_output=True, text=True, timeout=8)
        self.assertEqual(proc.returncode, code, (args, proc.stdout, proc.stderr))
        if code == 0:
            self.assertEqual(proc.stderr, "")
        return proc.stdout, proc.stderr

    def tool(self, name, script):
        path = self.tools / name
        path.write_text("#!/bin/sh\nset -eu\n" + script)
        path.chmod(0o700)

    def test_help_and_version(self):
        for arg in ("version", "-v", "--version"):
            self.assertEqual(self.command(arg)[0], f"omcli {VERSION}\n")
        for command in ("", "lockscreen", "sidecar", "ncdu", "iphone", "codex", "sentry", "update"):
            prefix = [command] if command else []
            text = self.command(*prefix, "help")[0]
            self.assertTrue(text.startswith(("Usage: omcli " + command).rstrip()))
            for arg in ("-h", "--help"):
                self.assertEqual(self.command(*prefix, arg)[0], text)
            if command not in ("update", "lockscreen"):
                self.assertEqual(self.command(*prefix)[0], text)

    def test_rejected_arguments(self):
        for request in ("unknown", "--version extra", "help extra", "lockscreen bogus",
                        "lockscreen status extra", "lockscreen doctor extra", "lockscreen help extra",
                        "ncdu read a b", "ncdu dump a b", "ncdu help extra", "ncdu list extra",
                        "ncdu prune --keep 00", "ncdu prune --keep -1", "ncdu prune --keep",
                        "sidecar list extra", "sidecar connect one two", "sidecar disconnect one two",
                        "iphone help extra", "iphone bogus", "codex recover extra", "codex unknown",
                        "update bogus", "update --check extra", "update --beta extra",
                        "sentry status extra", "sentry unknown"):
            with self.subTest(request=request):
                self.assertIn("omcli:", self.command(*request.split(), code=1)[1])
        for request in ("lock direct", "lock --method", "--method bad", "lock --method auto extra"):
            self.command("lockscreen", *request.split(), code=2)

    def test_optional_tools_and_update_help(self):
        self.env["PATH"] = str(self.tools)
        self.assertEqual(len([line for line in self.command()[0].splitlines() if "update" in line]), 1)
        update_help = self.command("update", "help")[0]
        self.assertIn("miniTools", update_help)
        self.assertIn("~/.local/share/omcli", update_help)
        self.assertNotIn("Homebrew", update_help)
        for option in ("--check", "--check-beta", "--beta", "--reset"):
            self.assertIn(option, update_help)
        self.assertIn("brew install libusbmuxd", self.command("iphone", "help")[0])
        self.assertIn("brew install libusbmuxd", self.command("iphone", "ssh", code=1)[1])
        for cmd in ([], ["list"], ["prune", "--dry-run"]):
            self.command("ncdu", *cmd)
        for cmd in (["read"], ["dump", "missing"], ["read", "missing"]):
            self.assertNotIn("brew install", self.command("ncdu", *cmd, code=1)[1])
        snapshot = self.home / "fixture.ncdu"
        snapshot.touch()
        for cmd in (["read", snapshot], ["dump", self.home]):
            self.assertIn("brew install ncdu", self.command("ncdu", *cmd, code=1)[1])
        self.assertFalse(Path(self.env["XDG_STATE_HOME"]).exists())

    def test_ncdu_managed_files(self):
        self.tool("ncdu", """
printf '%s\\n' "$@" > "$HOME/args"
while [ "$#" -gt 0 ]; do
    if [ "$1" = -O ]; then printf 'fixture' > "$2"; break; fi
    shift
done
exit "${MOCK_EXIT:-0}"
""")
        target = self.home / "Code folder"
        target.mkdir()
        (self.home / ".ncdu.999").touch()
        self.command("ncdu", "read", code=1)
        args = self.home / "args"
        self.command("ncdu", "dump")
        argv = args.read_text().splitlines()
        self.assertEqual(argv[:3], ["-0", "-x", "-t"])
        self.assertGreater(int(argv[3]), 0)
        self.assertEqual(argv[4], "-O")
        self.assertEqual(argv[6:], ["--exclude", "System", "--exclude", "Volumes",
                                   "--exclude", str(self.home / ".Trash"), "--", "/"])
        output, _ = self.command("ncdu", "dump", target)
        snapshot = Path(output.splitlines()[1].removeprefix("snapshot: "))
        self.assertTrue(snapshot.is_file())
        self.assertEqual(args.read_text().splitlines()[6:], ["--", str(target)])
        self.assertEqual(snapshot.parent.name.split("-")[-1], hashlib.sha256(os.fsencode(target)).hexdigest()[:8])
        self.assertEqual((snapshot.parent / "target").read_text(), str(target) + "\n")
        self.assertRegex(snapshot.name, r"^\d{8}-\d{6}-\d{3}\.ncdu$")
        self.command("ncdu", "dump", target, code=23, MOCK_EXIT="23")
        self.assertFalse(list(snapshot.parent.glob("*.partial.*")))
        for index in range(1, 5):
            newest = snapshot.parent / f"20991231-235959-{index:03}.ncdu"
            newest.touch()
        unknown = snapshot.parent / "foreign.ncdu"
        unknown.touch()
        for choice, expected in (([], newest), ([target], newest), ([snapshot], snapshot)):
            self.command("ncdu", "read", *choice)
            self.assertEqual(args.read_text().splitlines(), ["-f", str(expected), "--show-itemcount", "--show-percent"])
        listing = self.command("ncdu", "list")[0]
        self.assertIn(str(newest), listing.splitlines()[1])
        self.assertIn("would remove 2 snapshot(s)", self.command("ncdu", "prune", "--dry-run")[0])
        self.assertTrue(snapshot.exists())
        self.assertIn("removed 2 snapshot(s)", self.command("ncdu", "prune")[0])
        self.assertTrue(unknown.exists() and newest.exists())
        self.assertFalse(snapshot.exists())
        self.assertIn("removed 2 snapshot(s)", self.command("ncdu", "prune", "--keep", "1")[0])

    def test_sentry_offline(self):
        def status(reason, source, **env):
            text, _ = self.command("sentry", "status", **env)
            self.assertEqual(text.splitlines()[0], f"status={reason} source={source} version={VERSION}")
            self.assertNotIn(str(self.home), text)
            self.assertNotIn("example.invalid", text)
            return text
        status("no_dsn", "none")
        self.command("sentry", "test", code=2)
        path = self.home / ".config/omcli/sentry.dsn"
        path.parent.mkdir(parents=True, mode=0o700)
        path.write_text("https://" + "fixture@example.invalid/1\n")
        path.chmod(0o600)
        text = status("ready", "default_file")
        self.assertIn(f"environment=production release=omcli@{VERSION} error_sample_rate=1.0 timeout_seconds=2", text)
        status("disabled", "none", OMCLI_SENTRY_DISABLED="1")
        status("sampled_out", "file", OMCLI_SENTRY_DSN_FILE=str(path), OMCLI_SENTRY_SAMPLE_RATE="0")
        status("invalid_dsn", "environment", SENTRY_DSN="invalid")
        status("invalid_configuration", "default_file", OMCLI_SENTRY_TIMEOUT_SECONDS="6")
        status("unsafe_or_unreadable_file", "file", OMCLI_SENTRY_DSN_FILE="relative")
        path.chmod(0o644)
        status("unsafe_or_unreadable_file", "default_file")
        path.chmod(0o400)
        path.parent.chmod(0o755)
        status("unsafe_or_unreadable_file", "default_file")
        path.parent.chmod(0o700)
        path.rename(self.home / "private")
        path.symlink_to(self.home / "private")
        status("unsafe_or_unreadable_file", "default_file")

    def test_delegation(self):
        # Exercise the real exec path with a disposable, same-version Beta.
        root = self.home / ".local/share/omcli"
        tag = VERSION + "-beta.1"
        target = root / "releases" / tag
        self.tools = target / "bin"
        self.tools.mkdir(parents=True)
        (target / "VERSION").write_text(VERSION + "\n")
        (target / ".release-tag").write_text("v" + tag + "\n")
        (root / "current").symlink_to("releases/" + tag)
        self.tool("omcli", f"""
test "$OMCLI_USE_BUNDLED" = 1
test -z "${{SENTRY_DSN-}}${{SENTRY_AUTH_TOKEN-}}"
if [ "$1" = --version ]; then echo 'omcli {VERSION}'; else echo delegated; fi
""")
        self.assertEqual(self.command("help", OMCLI_USE_BUNDLED="0", SENTRY_DSN="privateFixture",
                                      SENTRY_AUTH_TOKEN="mockToken")[0], "delegated\n")
        self.assertIn("Usage:", self.command("help")[0])
        shutil.copy2(CLI, self.tools / "omcli")
        self.assertEqual(self.command("--version", OMCLI_USE_BUNDLED="0")[0], f"omcli {VERSION}\n")


if __name__ == "__main__":
    unittest.main()
