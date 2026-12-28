"""Repack the offline installer. Use only a trusted, sanitized Entware bundle."""
import gzip
import hashlib
import io
import os
from pathlib import Path
import re
import sys
import tarfile

ROOT = Path(__file__).resolve().parents[1]
OUT = ROOT / 'AirPrint-HP-M1132.command'


def read_payload(path):
    raw = path.read_bytes()
    if raw.startswith(b'#!'):
        header = raw[:2048]
        size = int(re.search(rb'(?m)^bytes=(\d+)$', header)[1])
        digest = re.search(rb'(?m)^expected=([a-f0-9]{64})$', header)[1]
        raw = raw[-size:]
        if hashlib.sha256(raw).hexdigest().encode() != digest:
            raise ValueError('Damaged input installer')
    return raw


def assemble(source):
    overrides = {f.relative_to(ROOT / 'config').as_posix(): f
                 for f in (ROOT / 'config').rglob('*') if f.is_file()}
    for binary in ('foo2zjs-hp', 'hp-raster'):
        f = ROOT / 'build' / binary
        if f.is_file():
            overrides['libexec/hp-m1132/' + binary] = f

    for binary in ('airscan', 'hp-scan', 'hp-broker'):
        f = ROOT / 'build' / binary
        if f.is_file():
            overrides['libexec/hp-airscan/' + binary] = f
    out = io.BytesIO()
    with tarfile.open(fileobj=io.BytesIO(read_payload(source)), mode='r:*') as archive, \
         gzip.GzipFile(fileobj=out, mode='wb', mtime=0) as compressed, \
         tarfile.open(fileobj=compressed, mode='w', format=tarfile.USTAR_FORMAT) as dest:
        for entry in archive:
            if entry.name.startswith('/') or '..' in Path(entry.name).parts:
                raise ValueError(entry.name)
            if entry.isfile():
                src = overrides.pop(entry.name, None)
                data = src.read_bytes() if src else archive.extractfile(entry).read()
                if entry.name == 'lib/opkg/status':
                    data = re.sub(rb'(?m)^Installed-Time: [0-9]+\n', b'', data)
                entry.size = len(data)
                dest.addfile(entry, io.BytesIO(data))
            else:
                dest.addfile(entry)
        # Older base images do not contain the supervisor.
        watch = 'etc/init.d/S90hp-watch'
        if watch in overrides:
            data = overrides.pop(watch).read_bytes()
            entry = tarfile.TarInfo(watch)
            entry.mode, entry.size = 0o755, len(data)
            dest.addfile(entry, io.BytesIO(data))
    if overrides:
        raise ValueError('Missing files in base bundle: ' + str(list(overrides)))
    payload = out.getvalue()
    launcher = (ROOT / 'installer/mac.sh').read_text()
    remote = (ROOT / 'installer/router.sh').read_text().rstrip()
    members = re.search(r"managed='([^']+)'", remote)[1].split()
    if any(not re.fullmatch(r'[A-Za-z0-9_][A-Za-z0-9_.-]*', part)
           for name in members for part in name.split('/')):
        raise ValueError('Invalid update path')
    launcher = launcher.replace('@HPFILES@', ' '.join(members))
    header = launcher.replace('@SIZE@', str(len(payload))).replace(
        '@HASH@', hashlib.sha256(payload).hexdigest()).replace('@REMOTE@', remote)
    blob = header.encode() + payload
    tmp = OUT.with_suffix('.tmp')
    tmp.write_bytes(blob)
    tmp.chmod(0o755)
    os.replace(tmp, OUT)
    (ROOT / 'SHA256SUMS').write_text(hashlib.sha256(blob).hexdigest() + '  ' + OUT.name + '\n')


if __name__ == '__main__':
    assemble(Path(sys.argv[1]) if len(sys.argv) > 1 else OUT)
