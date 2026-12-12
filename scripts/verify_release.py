"""Verify archive contents and run the native package offline. Python 3.9+."""
import hashlib
import platform
import re
import sqlite3
import stat
import struct
import subprocess
import sys
import tarfile
import tempfile
import zipfile
from pathlib import Path


def require(condition, message):
    if not condition:
        raise ValueError(message)


def check_binary(data, system, arch):
    arm = arch == "arm64"
    if system == "windows":
        offset = struct.unpack_from("<I", data, 60)[0]
        require(data[:2] == b"MZ" and data[offset:offset+4] == b"PE\0\0", "expected PE")
        machine = struct.unpack_from("<H", data, offset + 4)[0]
        require(machine == (0xAA64 if arm else 0x8664), "wrong PE CPU")
    elif system == "linux":
        require(data[:6] == b"\x7fELF\x02\x01", "expected ELF64")
        machine = struct.unpack_from("<H", data, 18)[0]
        require(machine == (183 if arm else 62), "wrong ELF CPU")
    else:
        magic, machine = struct.unpack_from("<II", data)
        require(magic == 0xFEEDFACF, "expected Mach-O")
        require(machine == (0x100000C if arm else 0x1000007), "wrong Mach-O CPU")


def unpack(path, dest, expected):
    if path.suffix == ".zip":
        with zipfile.ZipFile(path) as archive:
            require(archive.namelist() == expected, f"unexpected contents in {path}")
            for f in archive.infolist():
                mode = f.external_attr >> 16
                require(stat.S_ISREG(mode), f"not regular {f.filename}")
                (dest / f.filename).write_bytes(archive.read(f))
    else:
        with tarfile.open(path, "r:gz") as archive:
            require(archive.getnames() == expected, f"unexpected contents in {path}")
            for f in archive:
                mode = 0o755 if f.name == expected[0] or f.name.endswith(".sh") else 0o644
                require(f.isfile() and f.mode == mode, f"bad mode {f.name}")
                target = dest / f.name
                target.parent.mkdir(exist_ok=True)
                target.write_bytes(archive.extractfile(f).read())
                target.chmod(mode)


def check_maintenance(exe, root):
    # Keep the writer open to exercise committed pages still in the WAL.
    source = sqlite3.connect(root / "test.db")
    try:
        source.execute("PRAGMA journal_mode=WAL")
        source.execute("CREATE TABLE sample(value TEXT)")
        source.execute("INSERT INTO sample VALUES ('fixture')")
        source.commit()
        subprocess.run([exe, "backup", "-db", "test.db", "-out", "copy.db"],
                       cwd=root, check=True, timeout=15)
    finally:
        source.close()
    subprocess.run([exe, "restore", "-from", "copy.db", "-out", "recovery/bot.db"],
                   cwd=root, check=True, timeout=15)
    recovered = sqlite3.connect(root / "recovery/bot.db")
    try:
        require(recovered.execute("SELECT value FROM sample").fetchone() == ("fixture",),
                "restored data differs")
    finally:
        recovered.close()


def verify(folder):
    version = folder.name
    require(re.fullmatch(r"dev|v[0-9]+\.[0-9]+\.[0-9]+", version), "invalid version")
    sums = (folder / "SHA256SUMS").read_text().splitlines()
    require(len(sums) == 6, "expected six checksums")
    expected_files = {"SHA256SUMS"}
    cpu = platform.machine().lower()
    native_arch = {"amd64": "amd64", "x86_64": "amd64", "arm64": "arm64",
                   "aarch64": "arm64"}.get(cpu)
    for system in ("windows", "linux", "darwin"):
        for arch in ("amd64", "arm64"):
            ext = ".zip" if system == "windows" else ".tar.gz"
            filename = f"discord-bot-{version}-{system}-{arch}{ext}"
            expected_files.add(filename)
            path = folder / filename
            digest = hashlib.sha256(path.read_bytes()).hexdigest()
            require(f"{digest}  {filename}" in sums, f"checksum mismatch {filename}")
            binary = f"discord-bot-{system}-{arch}"
            if system == "windows":
                binary += ".exe"
            allowed = ["README.md", "setup-preview.svg", "LICENSE", ".env.example"]
            if system == "linux":
                binary = "bin/" + binary
                allowed += ["scripts/install.sh", "scripts/update.sh", "deploy/discord-bot.service"]
            with tempfile.TemporaryDirectory() as tmp:
                root = Path(tmp)
                unpack(path, root, [binary, *allowed])
                for name in allowed:
                    require((root / name).read_bytes() == Path(name).read_bytes().replace(b"\r\n", b"\n"),
                            f"unexpected content {name}")
                example = (root / ".env.example").read_text(encoding="utf8")
                for key in ["DISCORD_TOKEN", "DISCORD_GUILD_ID"]:
                    require([x for x in example.splitlines() if key in x] == [key + "="],
                            f"nonempty or missing {key}")
                exe = root / binary
                check_binary(exe.read_bytes(), system, arch)
                native = system == platform.system().lower() and arch == native_arch
                if native:
                    result = subprocess.check_output([exe, "-version"], cwd=root, timeout=15)
                    require(result.startswith(f"discord-bot {version} ({system}/{arch},".encode()), "wrong version")
                    (root / "fixture.env").write_text("DISCORD_TOKEN=fixture\nDISCORD_GUILD_ID=123456789012345678\n")
                    subprocess.run([exe, "-check", "-env-file", "fixture.env"], cwd=root, check=True, timeout=15)
                    check_maintenance(exe, root)
                print(filename, "native OK" if native else "archive OK")
    require({p.name for p in folder.iterdir()} == expected_files, "unexpected release files")


if __name__ == "__main__":
    verify(Path(sys.argv[1]).resolve())
