"""Use the pinned brew-ci packager and verify the same archive on both runners."""
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tarfile
import tempfile

ROOT = Path(__file__).resolve().parents[1]
TOOLS = Path(os.environ.get("BREW_CI", ROOT / ".release-automation")).resolve() / "scripts"
sys.path.insert(0, str(TOOLS))
from fast_release import manifest, verify_payload

PROGRAMS = ("omcli", "omcli-lockscreen", "omcli-sidecar")
DOCS = ("LICENSE", "LICENSE-APACHE", "LICENSE-GO", "LICENSE-SIDECARLAUNCHER", "NOTICE", "README.md")


def metadata():
    version = (ROOT / "VERSION").read_text().strip()
    if "RELEASE_JSON" in os.environ:
        meta = json.loads(os.environ["RELEASE_JSON"])
        if meta["version"] != version or meta["version_scheme"] != "compact":
            raise ValueError("candidate version mismatch")
    else:
        # Offline test identity, never used for publication.
        if version == "2026.12.28.2":
            version = "261229.1"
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
    for name in PROGRAMS:
        shutil.copy2(ROOT / "bin" / name, tmp / "bin" / name)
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
    for name in PROGRAMS:
        run("/usr/bin/codesign", "--verify", "--strict", directory / name)
        if run("/usr/bin/lipo", "-archs", directory / name) != "arm64":
            raise ValueError("wrong architecture")
        if "PrivateFrameworks" in run("/usr/bin/otool", "-L", directory / name):
            raise ValueError("unexpected static dependency")
    cli = directory / "omcli"
    if run(cli, "--version") != "omcli " + version:
        raise ValueError("wrong executable version")
    if run(cli, "sentry", "status") != f"status=no_dsn source=none version={version}":
        raise ValueError("reporting enabled unexpectedly")
    run(cli, "lockscreen", "status", codes=(0, 1, 3))
    if "direct.symbol=" not in run(directory / "omcli-lockscreen", "capabilities"):
        raise ValueError("missing capabilities")
    if "Usage: omcli sidecar" not in run(directory / "omcli-sidecar", "help"):
        raise ValueError("missing Sidecar entry")


def main(mode):
    os.chdir(ROOT)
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
            for name in PROGRAMS:
                data = tar.extractfile(f"omcli-{meta['version']}/bin/{name}").read()
                if mode == "build" and data != (ROOT / "bin" / name).read_bytes():
                    raise ValueError(f"packaged executable mismatch: {name}")
                (binaries / name).write_bytes(data)
                (binaries / name).chmod(0o700)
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
