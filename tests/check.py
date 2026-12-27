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
subprocess.run(['/bin/bash', '-n'], input=header, check=True)
subprocess.run(['/bin/sh', '-n', 'installer/router.sh'], check=True)
assert b'PubkeyAuthentication=no' in header
assert b'ssh-ed25519 ' not in header and b'@REMOTE@' not in header
assert b'@HOSTKEY@' not in header
with tarfile.open(fileobj=io.BytesIO(payload)) as archive:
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
