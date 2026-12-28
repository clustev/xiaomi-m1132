"""Audit the assembled file without contacting a router or printing."""
from pathlib import Path
import subprocess
import io
import re
import sys
import tarfile
sys.path.insert(0, 'installer')
from build import OUT, ROOT, read_payload

payload = read_payload(OUT)
header = OUT.read_bytes()[:-len(payload)]
import hashlib
blob = OUT.read_bytes()
assert hashlib.sha256(blob).hexdigest() == (ROOT / 'SHA256SUMS').read_text().split()[0]
assert (ROOT / 'installer/router.sh').read_bytes().rstrip() in header
subprocess.run(['/bin/bash', '-n'], input=header, check=True)
subprocess.run(['/bin/sh', '-n', 'installer/router.sh'], check=True)
assert b'PubkeyAuthentication=no' in header
assert b'ssh-ed25519 ' not in header and b'@REMOTE@' not in header
assert b'@HOSTKEY@' not in header and b'@HPFILES@' not in header
with tarfile.open(fileobj=io.BytesIO(payload)) as archive:
    for path in ('libexec/hp-airscan/airscan', 'libexec/hp-airscan/hp-scan',
                 'libexec/hp-airscan/hp-broker', 'libexec/hp-airscan/cjpeg',
                 'libexec/hp-m1132/hp-raster', 'libexec/hp-m1132/foo2zjs-hp',
                 'lib/cups/filter/hp-m1132', 'lib/cups/backend/hpguard',
                 'etc/init.d/S65hp-airscan', 'etc/init.d/S60cupsd', 'etc/init.d/S90hp-watch'):
        entry = archive.getmember(path)
        assert entry.isfile() and entry.mode & 0o111 and entry.size, path
        if path.startswith('libexec/'):
            elf = archive.extractfile(entry).read(20)
            assert elf[:6] == b'\x7fELF\x01\x01' and elf[18:20] == b'\x08\x00', path
    for m in archive:
        if m.isfile():
            assert not m.name.startswith(('home/', 'root/', 'var/', 'etc/shadow', 'etc/passwd', 'etc/ssl/private/')), m.name
            data = archive.extractfile(m).read()
            assert not re.search(rb'-----BEGIN [^\n]{0,20}PRIVATE KEY-----|vless://|/Users/[^/]+/Documents/|ssh-ed25519 ', data), m.name
    for f in (ROOT / 'config').rglob('*'):
        if f.is_file():
            assert archive.extractfile(f.relative_to(ROOT / 'config').as_posix()).read() == f.read_bytes()
    for path in ('etc/cups/printers.conf','etc/avahi/services/hp-m1132.service','etc/avahi/services/hp-airscan.service'):
        assert b'@UUID@' in archive.extractfile(path).read()
    assert b'Listen @IP@:631' in archive.extractfile('etc/cups/cupsd.conf').read()
    assert b'Allow from @NET@/24' in archive.extractfile('etc/cups/cupsd.conf').read()
print('PASS: archive, shell syntax, templates and exclusions')
