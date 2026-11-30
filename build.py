#!/usr/bin/env python3
"""Build the public launcher locally; no signing credentials, server files or publication."""
import argparse
import base64
import copy
import hashlib
import io
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile
from zipfile import ZipFile, ZipInfo, ZIP_DEFLATED

ROOT = Path(__file__).resolve().parent


def sha(data):
    return hashlib.sha256(data).hexdigest()


def encoded(value):
    return json.dumps(value, ensure_ascii=False, sort_keys=True, separators=(",", ":")).encode()


def prepare(without_branding=False):
    build = ROOT / "build"
    build.mkdir(exist_ok=True)
    version = (ROOT / "VERSION").read_text().strip()
    if not re.fullmatch(r"[0-9A-Za-z][0-9A-Za-z.+_-]{0,79}", version):
        raise ValueError("Invalid VERSION")
    public_key = (ROOT / "bootstrap/public-key.txt").read_bytes().strip()
    if len(base64.b64decode(public_key, validate=True)) != 32:
        raise ValueError("Expected a 32-byte Ed25519 public key")
    channel = copy.deepcopy(json.loads((ROOT / "bootstrap/channel.json").read_bytes()))
    brand = json.loads((ROOT / "branding.json").read_bytes())
    images = {}
    for field in ("logo", "background"):
        name = brand.get(field, "")
        if without_branding:
            brand[field] = ""
        elif name:
            if name != field + ".png":
                raise ValueError("Unexpected branding filename")
            images[name] = (ROOT / "branding" / name).read_bytes()
    buffer = io.BytesIO()
    with ZipFile(buffer, "w") as archive:
        for name, data in sorted(images.items()):
            archive.writestr(ZipInfo(name), data, compress_type=ZIP_DEFLATED)
    blob = buffer.getvalue()
    brand.update(archiveSha256=sha(blob), files={name: sha(data) for name, data in images.items()})
    channel.update(sequence=0, launcher={"version": version, "sha256": ""}, branding=brand)
    (build / "channel.json").write_bytes(encoded(channel))
    (build / "release.json").write_bytes(encoded(channel["pack"]))
    (build / "branding.zip").write_bytes(blob)
    (build / "public-key.txt").write_bytes(public_key)
    license_files = [ROOT / "LICENSE", ROOT / "THIRD_PARTY_NOTICES.md",
                     *sorted((ROOT / "LICENSES").glob("*.txt")),
                     ROOT / "third_party/rsrc/LICENSE.txt", ROOT / "third_party/rsrc/AUTHORS"]
    if not without_branding:
        license_files.append(ROOT / "branding/LICENSE.md")
    notices = "\n\n".join("--- " + str(path.relative_to(ROOT)) + " ---\n" + path.read_text(encoding="utf-8") for path in license_files)
    (build / "licenses.txt").write_text(notices, encoding="utf-8")
    return version


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--prepare-only", action="store_true", help="Generate local go:embed inputs without compiling")
    parser.add_argument("--without-branding", action="store_true", help="Do not embed the reserved CobbleThrone PNG/ICO")
    args = parser.parse_args()
    version = prepare(args.without_branding)
    if args.prepare_only:
        print("Prepared public build inputs; no mod binaries or private keys used.")
        return
    go = os.environ.get("GO", "go")
    host = subprocess.check_output([go, "env", "GOHOSTOS", "GOHOSTARCH"], text=True).splitlines()
    env = {**os.environ, "CGO_ENABLED": "0", "GOTOOLCHAIN": "local", "GOOS": host[0], "GOARCH": host[1]}
    # Keep optional external-fixture acceptance tests separate from the standalone build.
    env.pop("ANYTRY_TEST_PRISM_ZIP", None)
    test_log = ROOT / "build/tests.jsonl"
    with test_log.open("w", encoding="utf-8") as out:
        result = subprocess.run([go, "test", "-count=1", "-json", "./..."], cwd=ROOT, env=env,
                                stdout=out, stderr=subprocess.STDOUT)
    if result.returncode:
        print(test_log.read_text(encoding="utf-8")[-10000:])
        raise RuntimeError("Launcher tests failed")
    events = [json.loads(line) for line in test_log.read_text().splitlines() if line.startswith("{")]
    passed = [e["Test"] for e in events if e.get("Action") == "pass" and "Test" in e and "/" not in e["Test"]]
    skipped = [e["Test"] for e in events if e.get("Action") == "skip" and "Test" in e]
    resource = ROOT / "resources_windows_amd64.syso"
    resource.unlink(missing_ok=True)
    if not args.without_branding:
        subprocess.run([go, "run", "-mod=readonly", ".", "-arch", "amd64", "-ico", str(ROOT / "branding/cobblethrone.ico"),
                        "-o", str(resource)], cwd=ROOT / "third_party/rsrc", env=env, check=True)
    dist = ROOT / "dist"
    dist.mkdir(exist_ok=True)
    target = dist / "Cobblethrone.exe"
    with tempfile.TemporaryDirectory(dir=ROOT / "build") as temporary:
        staged = Path(temporary) / target.name
        subprocess.run([go, "build", "-trimpath", "-buildvcs=false", "-mod=readonly",
                        "-ldflags=-s -w -H=windowsgui -X main.launcherVersion=" + version,
                        "-o", str(staged), "."], cwd=ROOT, env={**env, "GOOS": "windows", "GOARCH": "amd64"}, check=True)
        os.replace(staged, target)
    notices = ROOT / "build/licenses.txt"
    shutil.copyfile(notices, dist / "LICENSES.txt")
    info = {"version": version, "target": "windows/amd64", "go": subprocess.check_output([go, "version"], text=True).strip(),
            "python": sys.version.split()[0], "tests_passed": len(passed), "tests_skipped": skipped,
            "embedded_mod_binaries": False, "branding_embedded": not args.without_branding,
            "authenticode_signed": False, "publication_performed": False,
            "public_key_sha256": sha((ROOT / "bootstrap/public-key.txt").read_bytes()), "exe_sha256": sha(target.read_bytes())}
    (dist / "BUILD_INFO.json").write_text(json.dumps(info, indent=2) + "\n")
    bundle = dist / ("Cobblethrone-launcher-" + version + "-windows-x64.zip")
    with ZipFile(bundle, "w", ZIP_DEFLATED) as archive:
        for path in (target, dist / "LICENSES.txt", ROOT / "README.md", dist / "BUILD_INFO.json"):
            archive.write(path, path.name)
    (dist / "SHA256SUMS").write_text("".join(sha(path.read_bytes()) + "  " + path.name + "\n"
        for path in sorted(dist.iterdir()) if path.is_file() and path.name != "SHA256SUMS"))
    print(f"PASS: {len(passed)} tests; skipped: {', '.join(skipped) or 'none'}")
    print("Built dist/Cobblethrone.exe (Windows x64, unsigned); nothing published.")
    print("SHA-256:", info["exe_sha256"])


if __name__ == "__main__":
    main()
