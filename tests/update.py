"""Exercise the actual shell transaction on a private copy without invoking init."""
from pathlib import Path
import tempfile
import subprocess

router = Path("installer/router.sh").read_text()
functions = router[router.index('hash_file(){'):router.index('if [ "$mode" = install ] ||')]
watch = Path("config/etc/init.d/S90hp-watch").read_text()
cases = ('plan', 'update', 'again', 'busy', 'failure', 'symlink', 'conflict', 'wait')
for case in cases:
    with tempfile.TemporaryDirectory() as tmp:
        base = Path(tmp)
        live, new = base / 'opt', base / 'stage/opt'
        paths = ['libexec/hp-airscan/airscan', 'lib/cups/backend/hpguard', 'etc/init.d/S90hp-watch']
        for name in paths + ['etc/init.d/S65hp-airscan', 'etc/cups/printers.conf',
                             'lib/opkg/status', 'etc/avahi/services/hp-airscan.service',
                             'bin/personal', 'var/run/sentinel']:
            for root in (live, new):
                if root == live and name == paths[-1] and case != 'again':
                    continue
                file = root/name
                file.parent.mkdir(parents=True, exist_ok=True)
                file.write_text('#!/bin/sh\n# ' + ('new' if root == new or case == 'again' else 'old') + '\n')
                file.chmod(0o755)
        if case == 'symlink':
            (live/paths[1]).unlink()
            (live/paths[1]).symlink_to(live/'bin/personal')
        original = {f.relative_to(live): f.read_bytes() for f in live.rglob('*') if f.is_file()}
        code = '''set -eu
usb=$1
dest=$usb/opt
stage=$usb/stage
d=$stage/opt
scenario=$2
mode=update
if [ "$scenario" = plan ]; then mode=plan; fi
managed=$3
''' + functions + '''
fail(){ echo "$*" >&2; exit 1; }
clean(){ :; }
sync(){ :; }
sleep(){ :; }
flock(){
    if [ "$scenario" = wait ]; then [ "$attempts" -ge 2 ]; return; fi
    [ "$scenario" != conflict ]
}
free_hp(){ [ "$scenario" != busy ] || fail busy; }
healthy_hp(){ :; }
service_cmd(){
    echo "$1 $2" >> "$usb/events"
    if [ "$scenario" = failure ] && [ "$1" = "$watch" ] && [ "$2" = start ]; then return 1; fi
    return 0
}
update_hp
'''
        res = subprocess.run(['/bin/sh','-c',code,'test',str(base),case,' '.join(paths)],
                             text=True,capture_output=True)
        assert bool(res.returncode) == (case in ('failure','busy','symlink','conflict')), (case,res)
        for key, old in original.items():
            value = (live/key).read_bytes()
            if case in ('update','wait') and str(key) in paths:
                assert b'# new' in value
            else:
                assert old == value, (case,key,res)
        assert (live/paths[-1]).exists() == (case in ('update','again','wait')), (case, res)
        copies = list(base.glob('hp-backup-*'))
        assert len(copies) == int(case in ('update','failure','wait')), (case,res)
        if copies:
            assert (copies[0]/paths[0]).read_bytes() == original[Path(paths[0])]
        if case == 'again':
            assert 'S65hp-airscan stop' not in (base/'events').read_text()
        print('PASS update',case)

cycle = watch[watch.index('cycle(){'):watch.index('supervise(){')]
cycle = cycle.replace('/proc/mounts','"$usb/mounts"').replace('/opt/etc/cups/cupsd.conf','"$usb/listen"')
cycle = cycle.replace('/dev/usb/lp0','/dev/null')
with tempfile.TemporaryDirectory() as tmp:
    code = '''usb=$1
self=/bin/sh
echo "test /opt ext4" > "$usb/mounts"
echo "Listen 192.168.1.2:631" > "$usb/listen"
log(){ :; }
healthy(){ [ "$1" != "$bad" ]; }
recover(){ echo "$1" >> "$usb/events"; }
nvram(){ echo 1; }
ip(){ echo "inet 192.168.1.2/24 "; }
netstat(){ :; }
missing= avahi_at=0 cups_at=0 scan_at=0 raw_at=0 now=0
''' + cycle + '''
for bad in ok scan scan scan cups cups avahi avahi raw raw; do
    now=$((now+20))
    cycle || exit 1
done
bad=scan
now=500
cycle
cycle
'''
    subprocess.run(['/bin/sh','-c',code,'test',tmp],check=True)
    assert (Path(tmp)/'events').read_text().split()==['scan','cups','avahi','raw','scan']
    print("PASS watch debounce, independent cooldown and recovery")
