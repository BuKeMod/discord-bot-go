"""Verify archive contents and run the native package offline. Python 3.9+."""
import hashlib
import json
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
                target = dest / f.filename
                target.parent.mkdir(exist_ok=True)
                target.write_bytes(archive.read(f))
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


def check_guides(root, standalone):
    for guide in [root / "README.md", *(root / "docs").glob("*.md")]:
        text = guide.read_text(encoding="utf8")
        if guide.name in ("README.md", "installation.md"):
            require(standalone in text, f"{guide.name} missing {standalone}")
        for link in re.findall(r"\]\(([^)]+)\)", text):
            if link.startswith("https://"):
                continue
            name, _, anchor = link.partition("#")
            target = (guide.parent / name).resolve() if name else guide
            require(target.is_relative_to(root.resolve()) and target.is_file(),
                    f"missing offline link in {guide.name}: {link}")
            if anchor:
                headings = re.findall(r"^#+ (.+)$", target.read_text(encoding="utf8"), re.M)
                require(anchor in [h.lower().replace(" ", "-") for h in headings],
                        f"missing heading in {guide.name}: {link}")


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
    require(len(sums) == 12, "expected checksums for six archives and six binaries")
    expected_files = {"SHA256SUMS"}
    native_count = 0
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
            raw = folder / binary
            expected_files.add(binary)
            raw_digest = hashlib.sha256(raw.read_bytes()).hexdigest()
            require(f"{raw_digest}  {binary}" in sums, f"checksum mismatch {binary}")
            allowed = ["README.md", "setup-preview.svg", "LICENSE", ".env.example",
                       "docs/installation.md", "docs/usage.md", "docs/maintenance.md", "docs/development.md"]
            if system == "linux":
                binary = "bin/" + binary
                allowed += ["scripts/install.sh", "scripts/update.sh", "scripts/get.sh", "deploy/discord-bot.service"]
            with tempfile.TemporaryDirectory() as tmp:
                root = Path(tmp)
                unpack(path, root, [binary, *allowed])
                for name in allowed:
                    require((root / name).read_bytes() == Path(name).read_bytes().replace(b"\r\n", b"\n"),
                            f"unexpected content {name}")
                check_guides(root, raw.name)
                example = (root / ".env.example").read_text(encoding="utf8")
                active = [x.strip() for x in example.splitlines() if x.strip() and not x.lstrip().startswith("#")]
                require(active == ["DISCORD_TOKEN="], "expected a token-only example without credentials")
                exe = root / binary
                require(hashlib.sha256(exe.read_bytes()).hexdigest() == raw_digest,
                        f"archive and standalone binary differ for {binary}")
                check_binary(exe.read_bytes(), system, arch)
                native = system == platform.system().lower() and arch == native_arch
                if native:
                    native_count += 1
                    result = subprocess.check_output([exe, "-version"], cwd=root, timeout=15)
                    require(result.startswith(f"discord-bot {version} ({system}/{arch},".encode()), "wrong version")
                    (root / "fixture.env").write_text("DISCORD_TOKEN=fixture\n")
                    output = subprocess.check_output([exe, "-check", "-env-file", "fixture.env"],
                                                     cwd=root, timeout=15)
                    records = [json.loads(line) for line in output.splitlines() if line.startswith(b"{")]
                    commands = {cmd for record in records for cmd in record.get("commands", [])}
                    guide = (root / "docs/usage.md").read_text(encoding="utf8")
                    documented = set(re.findall(r"`/([a-z_]+)(?=[` ])", guide))
                    require({"ping", "setup", "repair", "ticket"} <= documented <= commands,
                            f"check command names in usage.md: {documented - commands}")
                    check_maintenance(exe, root)
                print(filename, "native OK" if native else "archive OK")
    require(native_count == 1,
            f"expected one native package execution, got {native_count} for {platform.system()}/{platform.machine()}")
    require({p.name for p in folder.iterdir()} == expected_files, "unexpected release files")


if __name__ == "__main__":
    verify(Path(sys.argv[1]).resolve())
