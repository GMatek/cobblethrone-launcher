#!/usr/bin/env python3
"""Scan a public source copy and its build artifacts without printing secret values."""
import argparse
import base64
import io
import json
from pathlib import Path
import re
import tempfile
from zipfile import ZipFile, is_zipfile

ROOT = Path(__file__).resolve().parent
RULES = {
    "private-key": rb"-----BEGIN (?:RSA |EC |DSA |OPENSSH |ENCRYPTED )?PRIVATE KEY-----",
    "github-token": rb"\b(?:gh[pousr]_[A-Za-z0-9]{36,}|github_pat_[A-Za-z0-9_]{40,})\b",
    "gitlab-token": rb"\bglpat-[A-Za-z0-9_-]{20,}\b",
    "aws-access-key": rb"\b(?:AKIA|ASIA)[A-Z0-9]{16}\b",
    "slack-token": rb"\bxox[baprs]-[A-Za-z0-9-]{20,}\b",
    "google-api-key": rb"\bAIza[A-Za-z0-9_-]{35}\b",
    "jwt": rb"\beyJ[A-Za-z0-9_-]{12,}\.[A-Za-z0-9_-]{12,}\.[A-Za-z0-9_-]{12,}\b",
    "credential-in-url": rb"https?://[^\s/\"'<>]+:[^\s/\"'<>]+@",
    "password-hash": rb"\$2[aby]\$\d\d\$[./A-Za-z0-9]{53}",
    "private-network": rb"\b(?:10\.\d{1,3}\.\d{1,3}\.\d{1,3}|192\.168\.\d{1,3}\.\d{1,3}|172\.(?:1[6-9]|2\d|3[01])\.\d{1,3}\.\d{1,3})\b",
    "private-local-path": rb"/(?:srv|home|Users)/[A-Za-z0-9_.-]+/",
    "credential-assignment": rb"(?i)\b(?:password|passwd|client_secret|access_token|refresh_token|api_key)\s*[\"']?\s*[:=]\s*[\"'][^\"'\s]{12,}[\"']",
}
COMPILED = {name: re.compile(pattern) for name, pattern in RULES.items()}
FORBIDDEN_DIRS = {".git", ".runtime", ".aws", ".ssh", ".codex", "world", "world_nether", "world_the_end", "plugins", "server-plugin", "saves"}
FORBIDDEN_SUFFIXES = {".pem", ".key", ".pfx", ".p12", ".jks", ".jar", ".mca", ".nbt", ".secret"}
FORBIDDEN_NAMES = {"accounts.json", "accounts.properties", "server.properties", "ops.json", "whitelist.json", "id_rsa", "id_ed25519"}


def inspect_bytes(name, data, findings):
    for rule, pattern in COMPILED.items():
        match = pattern.search(data)
        if match:
            findings.append({"path": name, "rule": rule, "line": data[:match.start()].count(b"\n") + 1})


def inspect_name(name, findings):
    parts = Path(name).parts
    filename = parts[-1] if parts else ""
    if any(part in FORBIDDEN_DIRS for part in parts) or filename.startswith(".env") or filename in FORBIDDEN_NAMES or Path(filename).suffix.lower() in FORBIDDEN_SUFFIXES:
        findings.append({"path": name, "rule": "forbidden-file-or-directory"})


def scan(root):
    findings, files, members, total = [], 0, 0, 0
    for path in sorted(root.rglob("*")):
        rel = str(path.relative_to(root))
        if "__pycache__" in path.relative_to(root).parts:
            continue
        if path.is_symlink():
            findings.append({"path": rel, "rule": "symbolic-link"})
            continue
        inspect_name(rel, findings)
        if not path.is_file():
            continue
        data = path.read_bytes(); files += 1; total += len(data)
        inspect_bytes(rel, data, findings)
        if is_zipfile(io.BytesIO(data)):
            with ZipFile(io.BytesIO(data)) as archive:
                for member in archive.infolist():
                    name = rel + "!" + member.filename
                    inspect_name(member.filename, findings)
                    if member.filename.startswith(("/", "\\")) or ".." in Path(member.filename).parts:
                        findings.append({"path": name, "rule": "archive-path-traversal"})
                    if member.file_size > 64 * 1024 * 1024:
                        findings.append({"path": name, "rule": "archive-member-too-large"})
                        continue
                    if not member.is_dir():
                        content = archive.read(member); members += 1; total += len(content)
                        inspect_bytes(name, content, findings)
    public_key = root / "bootstrap/public-key.txt"
    key_valid = False
    if public_key.is_file():
        try:
            key_valid = len(base64.b64decode(public_key.read_bytes().strip(), validate=True)) == 32
        except ValueError:
            pass
        if not key_valid:
            findings.append({"path": "bootstrap/public-key.txt", "rule": "invalid-public-key"})
    return {"files_scanned": files, "archive_members_scanned": members, "bytes_scanned": total,
            "public_ed25519_key_valid": key_valid, "git_history_present": (root / ".git").exists(),
            "findings": findings}


def self_test():
    with tempfile.TemporaryDirectory(prefix="launcher-audit-controls-") as temporary:
        root = Path(temporary)
        (root / ".env").write_text("FIXTURE=control\n")
        (root / "example.txt").write_text("-----BEGIN " + "OPENSSH " + "PRIVATE KEY-----\n")
        (root / "token.txt").write_text("ghp_" + "A" * 36)
        with ZipFile(root / "example.zip", "w") as archive:
            archive.writestr("accounts.properties", "fixture")
            archive.writestr("nested.txt", "AKIA" + "Z" * 16)
        rules = {item["rule"] for item in scan(root)["findings"]}
        assert {"private-key", "github-token", "aws-access-key", "forbidden-file-or-directory"} <= rules
    print("PASS: negative controls detected (private key, token, environment file, archive contents).")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--self-test", action="store_true")
    args = parser.parse_args()
    if args.self_test:
        self_test()
    report = scan(ROOT)
    print(json.dumps(report, indent=2))
    raise SystemExit(1 if report["findings"] else 0)


if __name__ == "__main__":
    main()
