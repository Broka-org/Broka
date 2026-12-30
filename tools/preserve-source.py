#!/usr/bin/env python3
"""Stream a full MySQL/MariaDB dump and media to encrypted, verifiable files."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import stat
import subprocess as sp
import sys
import tempfile

BLOCK = 1024 * 1024
GPG = ["gpg", "--no-options", "--batch", "--no-tty", "--no-auto-key-retrieve"]
MANIFEST = "inventory.json.gpg"


def copy_hash(source, sink=None):
    digest = hashlib.sha256()
    size = 0
    while block := source.read(BLOCK):
        digest.update(block)
        size += len(block)
        if sink is not None:
            sink.write(block)
    if size == 0:
        raise ValueError("empty input")
    return {"bytes": size, "sha256": digest.hexdigest()}


def sealed(path, recipient):
    return [*GPG, "--output", str(path), "--recipient", recipient, "--encrypt"]


def archive_stream(path, command, recipient):
    with sp.Popen(command, stdout=sp.PIPE, stdin=sp.DEVNULL) as reader:
        with reader.stdout, sp.Popen(sealed(path, recipient), stdin=sp.PIPE) as writer:
            with writer.stdin:
                record = copy_hash(reader.stdout, writer.stdin)
        if writer.returncode:
            raise ValueError(f"encryption failed for {path.name}")
    if reader.returncode:
        raise ValueError(f"source command failed for {path.name}")
    return record


def create(args):
    target = args.directory.absolute()
    parent = target.parent.resolve(strict=True)
    if target.exists() or target.is_symlink():
        raise ValueError("choose a new destination")
    if not re.fullmatch(r"[a-zA-Z0-9_][a-zA-Z0-9_$-]{0,63}", args.database):
        raise ValueError("invalid database name")
    if not re.fullmatch(r"(?:[a-fA-F0-9]{40}|[a-fA-F0-9]{64})", args.recipient):
        raise ValueError("use the complete trusted recipient fingerprint")
    auth = args.client_config.resolve(strict=True)
    info = auth.stat()
    if not stat.S_ISREG(info.st_mode) or info.st_uid != os.geteuid() or info.st_mode & 0o077:
        raise ValueError("use an owner-only client configuration file")
    roots = [p.resolve(strict=True) for p in args.media]
    if len(roots) > 999 or len(set(roots)) != len(roots):
        raise ValueError("duplicate or excessive media roots")
    for root in roots:
        if not root.is_dir() or parent.is_relative_to(root) or auth.is_relative_to(root):
            raise ValueError("media must exclude the output and client credentials")
    dump = args.dump or shutil.which("mariadb-dump") or shutil.which("mysqldump")
    if not dump:
        raise ValueError("install mariadb-dump or mysqldump")
    commands = {"database.sql.gpg": [
        dump, "--defaults-file=" + str(auth), "--single-transaction", "--quick",
        "--hex-blob", "--routines", "--events", "--triggers", "--skip-lock-tables",
        "--no-tablespaces", args.database,
    ]}
    for number, root in enumerate(roots, 1):
        commands[f"media-{number:03d}.tar.gpg"] = [
            "tar", "--format=pax", "--acls", "--xattrs", "-C", str(root), "-cf", "-", "."
        ]
    with tempfile.TemporaryDirectory(dir=parent, prefix=".preserve-") as work:
        staging = Path(work)
        files = {name: archive_stream(staging / name, cmd, args.recipient)
                 for name, cmd in commands.items()}
        inventory = {"format": 1, "database": args.database,
                     "media": [str(p) for p in roots], "files": files}
        sp.run(sealed(staging / MANIFEST, args.recipient), check=True,
               input=json.dumps(inventory, ensure_ascii=False).encode())
        with (staging / "SHA256SUMS").open("x") as sums:
            for name in [*files, MANIFEST]:
                with (staging / name).open("rb") as stream:
                    digest = copy_hash(stream)["sha256"]
                sums.write(f"{digest}  {name}\n")
        # Never replace an existing directory. Publish the completion marker last.
        target.mkdir(mode=0o700)
        try:
            for name in [*files, MANIFEST, "SHA256SUMS"]:
                (staging / name).rename(target / name)
        except BaseException:
            for name in [*files, MANIFEST, "SHA256SUMS"]:
                (target / name).unlink(missing_ok=True)
            target.rmdir()
            raise
    print(f"Encrypted database and {len(roots)} media archives. Verify on the recovery host.")


def verify(args):
    root = args.directory.resolve(strict=True)
    if (root / MANIFEST).is_symlink() or not (root / MANIFEST).is_file():
        raise ValueError("invalid inventory path")
    raw = sp.run([*GPG, "--max-output", "8388608", "--decrypt", str(root / MANIFEST)],
                 stdout=sp.PIPE, check=True)
    inventory = json.loads(raw.stdout)
    if inventory["format"] != 1 or not isinstance(inventory["media"], list):
        raise ValueError("unknown inventory")
    count = len(inventory["media"])
    if count > 999:
        raise ValueError("too many archives")
    names = ["database.sql.gpg"] + [f"media-{n:03d}.tar.gpg" for n in range(1, count + 1)]
    if set(names) != set(inventory["files"]):
        raise ValueError("incomplete inventory")
    for name in names:
        path = root / name
        if not path.is_file() or path.is_symlink():
            raise ValueError(f"missing regular file {name}")
        with sp.Popen([*GPG, "--decrypt", str(path)], stdout=sp.PIPE) as proc:
            with proc.stdout:
                actual = copy_hash(proc.stdout)
        if proc.returncode or actual != inventory["files"][name]:
            raise ValueError(f"verification failed for {name}")
    print(f"Verified the decrypted sizes and SHA-256 digests of {len(names)} files.")


def main():
    os.umask(0o077)
    parser = argparse.ArgumentParser(description=__doc__)
    modes = parser.add_subparsers(dest="action", required=True)
    new = modes.add_parser("create")
    new.add_argument("directory", type=Path)
    new.add_argument("--database", required=True)
    new.add_argument("--client-config", type=Path, required=True)
    new.add_argument("--recipient", required=True)
    new.add_argument("--media", type=Path, action="append", default=[])
    new.add_argument("--dump", help="path of the matching dump client")
    modes.add_parser("verify").add_argument("directory", type=Path)
    args = parser.parse_args()
    (create if args.action == "create" else verify)(args)


if __name__ == "__main__":
    try:
        main()
    except (OSError, KeyError, ValueError, TypeError, sp.CalledProcessError) as error:
        sys.exit(f"preserve-source: {error}")
