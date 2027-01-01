"""Check the single-binary archive with the pinned release-ci verifier."""
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tarfile
import tempfile

ROOT = Path(__file__).resolve().parents[1]
TOOLS = Path(os.environ.get("RELEASE_CI", ROOT / ".release-automation")).resolve() / "scripts"
sys.path.insert(0, str(TOOLS))
from fast_release import manifest, verify_payload

DOCS = ("LICENSE", "LICENSE-APACHE", "LICENSE-GO", "LICENSE-SIDECARLAUNCHER", "NOTICE", "README.md")


def metadata():
    version = (ROOT / "VERSION").read_text().strip()
    if "RELEASE_JSON" in os.environ:
        meta = json.loads(os.environ["RELEASE_JSON"])
        if meta["version"] != version or meta["version_scheme"] != "compact":
            raise ValueError("candidate version mismatch")
    else:
        # Offline test identity, never used for publication.
        sha = subprocess.check_output(["git", "rev-parse", "HEAD"], text=True).strip()
        tree = subprocess.check_output(["git", "rev-parse", "HEAD^{tree}"], text=True).strip()
        meta = dict(product="omcli", version=version, version_scheme="compact", source=sha,
                    candidate=sha, tree=tree, run_id=1, stable_tag=f"v{version}",
                    beta_tag=f"v{version}-beta.1")
    for field, ref in (("candidate", "HEAD"), ("tree", "HEAD^{tree}")):
        if subprocess.check_output(["git", "rev-parse", ref], text=True).strip() != meta[field]:
            raise ValueError(f"wrong checkout for {field}")
    return meta


def build(meta, dist, tmp):
    version = meta["version"]
    subprocess.run(["make", "build", "VERSION=" + version], check=True)
    (tmp / "VERSION").write_text(version + "\n")
    (tmp / "bin").mkdir()
    shutil.copy2(ROOT / "bin/omcli", tmp / "bin/omcli")
    for name in DOCS:
        shutil.copy2(ROOT / name, tmp / name)
    archive = dist / f"omcli-{version}.tar.gz"
    for output in (archive, tmp / "repeat.tar.gz"):
        subprocess.run([sys.executable, "-I", TOOLS / "package_release.py", "--name", "omcli",
                        "--version", version, "--output", output, "VERSION", "bin", *DOCS],
                       cwd=tmp, check=True)
    if archive.read_bytes() != (tmp / "repeat.tar.gz").read_bytes():
        raise ValueError("non-reproducible package")
    manifest(meta, dist)


def native(directory, version):
    if sys.platform != "darwin":
        raise RuntimeError("native validation requires macOS")
    env = dict(HOME=str(directory), PATH="/usr/bin:/bin", OMCLI_USE_BUNDLED="1")
    def run(*args, codes=(0,)):
        proc = subprocess.run(args, env=env, cwd=directory, timeout=10, capture_output=True, text=True)
        if proc.returncode not in codes:
            raise RuntimeError(f"{args} returned {proc.returncode}: {proc.stderr}")
        return proc.stdout.strip()
    cli = directory / "omcli"
    run("/usr/bin/codesign", "--verify", "--strict", cli)
    if run("/usr/bin/lipo", "-archs", cli) != "arm64":
        raise ValueError("wrong architecture")
    if "PrivateFrameworks" in run("/usr/bin/otool", "-L", cli):
        raise ValueError("unexpected static dependency")
    if run(cli, "--version") != "omcli " + version:
        raise ValueError("wrong executable version")
    if run(cli, "sentry", "status") != f"status=no_dsn source=none version={version}":
        raise ValueError("reporting enabled unexpectedly")
    run(cli, "lockscreen", "status", codes=(0, 1, 3))
    if "direct.symbol=" not in run(cli, "--internal-lockscreen", "capabilities"):
        raise ValueError("missing capabilities")
    if "Usage: omcli sidecar" not in run(cli, "sidecar", "help"):
        raise ValueError("missing Sidecar entry")


def main(mode):
    os.chdir(ROOT)
    if "RELEASE_POLICY" not in os.environ:
        if os.environ.get("GITHUB_ACTIONS") or "RELEASE_JSON" in os.environ:
            raise ValueError("missing trusted workflow policy")
        os.environ.setdefault("GITHUB_REPOSITORY", "oh-my-brew/omcli")
        os.environ["RELEASE_POLICY"] = json.dumps(dict(repository="oh-my-brew/omcli", product="omcli",
                                                      archive="binary-tar", version_file="VERSION", binaries=["omcli"]))
    if json.loads(os.environ["RELEASE_POLICY"])["binaries"] != ["omcli"]:
        raise ValueError("expected only bin/omcli")
    meta = metadata()
    dist = ROOT / "dist"
    with tempfile.TemporaryDirectory() as tmp:
        scratch = Path(tmp)
        if mode == "build":
            build(meta, dist, scratch)
        payload = verify_payload(meta, dist)
        archive = dist / payload["asset"]
        binaries = scratch / "checked"
        binaries.mkdir()
        with tarfile.open(archive) as tar:
            entry = tar.getmember(f"omcli-{meta['version']}/bin/omcli")
            if not entry.isfile() or not entry.mode & 0o100:
                raise ValueError("missing executable mode")
            data = tar.extractfile(entry).read()
            if mode == "build" and data != (ROOT / "bin/omcli").read_bytes():
                raise ValueError("packaged executable mismatch")
            if not all(marker in data for marker in (meta["version"].encode() + b"\0",
                                                     b"SACLockScreenImmediate", b"SidecarDisplayManager")):
                raise ValueError("missing version or native entry in Mach-O")
            (binaries / "omcli").write_bytes(data)
            (binaries / "omcli").chmod(0o700)
        if mode == "native":
            native(binaries, meta["version"])
        else:
            subprocess.run(["go", "run", "./tests/artifact.go", binaries], check=True)
            subprocess.run(["go", "test", "-count=1", "-run", "^TestPackagedUpdate$", "./internal/cli"],
                           env=dict(os.environ, OMCLI_TEST_ARCHIVE=str(archive)), check=True)
        print(mode, payload["asset"], archive.stat().st_size, payload["sha256"])


if __name__ == "__main__":
    if sys.argv[1:] not in (["build"], ["reuse"], ["native"]):
        raise SystemExit("expected build, reuse or native")
    main(sys.argv[1])
