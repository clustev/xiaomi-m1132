"""Simulate CUPS and HP replies. No printer, network connection or root needed."""
from pathlib import Path
from tempfile import TemporaryDirectory
import subprocess

source = Path("config/lib/cups/backend/hpguard").read_text()
with TemporaryDirectory() as tmp:
    root = Path(tmp)
    script = root / "hpguard"
    # Replace the transport before running any code. Fail closed on changes.
    patched = (source.replace("/opt/lib/cups/backend/socket", "fake_send")
               .replace("/opt/var/spool/hp-m1132", tmp)
               .replace("/dev/usb/lp0", "/dev/null")
               .replace("/proc/uptime", str(root / "clock"))
               .replace("/bin/ip -4 addr show dev apcli0", "echo 'inet 192.0.2.10/24'")
               .replace("/usr/bin/wget", "fake_status")
               .replace("sleep 2", ":")
               .replace("set -eu", """set -eu
fake_send(){ cat >/dev/null; echo sent >> sends; }
fake_status(){
  case "$round" in
    1) echo 'media-empty-error toner-low-warning';;
    2) echo cover-open-error;;
    3) echo media-jam-error;;
    *) echo none;;
  esac
}"""))
    assert not any(x in patched for x in ('/opt/lib/', '/dev/usb/', '/opt/var/', 'wget', '/bin/ip'))
    script.write_text(patched)
    (root / "clock").write_text("123.0 0.0\n")
    def run():
        return subprocess.run(['bash', str(script), '1', 'user', 'test', '1', ''],
                              input=b'x'*280, cwd=root, capture_output=True, check=True).stderr.decode()
    alerts = run()
    for reason in ('media-empty-error', 'toner-low-warning', 'cover-open-error', 'media-jam-error'):
        assert alerts.count("STATE: +" + reason) == alerts.count("STATE: -" + reason) == 1, alerts
    assert "Suppressed duplicate" in run()
    assert (root / "sends").read_text() == "sent\n"
    print("PASS: printer reasons, clearing and duplicate suppression")
