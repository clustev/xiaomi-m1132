from pathlib import Path
import subprocess,tempfile,os
s=Path('installer/router.sh').read_text()
setup=s[s.index('stage="$usb'):s.index('echo "Получаю')]
finish=s[s.index('[ ! -e "$backup"'):]
for old,broken in [(0,0),(1,0),(1,1)]:
 with tempfile.TemporaryDirectory() as tmp:
    folder=Path(tmp).resolve()
    if old:
        (folder/'opt').mkdir()
        (folder/'opt'/'before').write_text('my data')
    pre='''set -eu
usb=$1
dest=$usb/opt
settings(){ :; }
sync(){ :; }
fail(){ exit 1; }
'''
    run=pre+setup+'d=$stage/opt\nmkdir "$d"\ntouch "$d/new"\n'
    if broken:run+='d=$stage/no-source\n'
    r=subprocess.run(['/bin/sh','-c',run+finish,'test',str(folder)],text=True,capture_output=True)
    assert bool(r.returncode)==bool(broken), r
    assert (folder/'opt'/'new').exists()==(not broken)
    assert not list(folder.glob('.airprint-*'))
    if old:
        copies=list(folder.rglob('before'))
        assert len(copies)==1 and copies[0].read_text()=='my data'
        assert (copies[0].parent.name=='opt')==bool(broken)
    print('PASS', 'previous=',old,'simulated failure=',broken)
