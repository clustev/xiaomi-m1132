set -eu
PATH=/bin:/sbin:/usr/bin:/usr/sbin
export PATH
umask 077
fail(){ echo "Остановлено. $*" >&2; exit 1; }
[ "$(nvram get productid)" = MI-MINI ] && [ "$(uname -m)" = mips ] && [ "$(uname -r)" = 3.4.113 ] && [ "$(nvram get firmver)" = 3.4.3.9 ] || fail "Нужен Xiaomi Mi Mini с Padavan 3.4.3.9 и ядром 3.4.113."
[ "$(awk '/^Uid:/{print $2}' /proc/self/status)" = 0 ] || fail "Нужен SSH администратора."
grep -q '^nobody:[^:]*:99:99:' /etc/passwd && grep -q '^nogroup:[^:]*:99:' /etc/group || fail "Проверьте системные учётные записи прошивки."
ip -4 addr show dev apcli0 2>/dev/null | grep -Fq "inet $host/24 " || fail "Указанный адрес должен принадлежать apcli0 с маской /24."
network=${host%.*}.0
set -- $(awk '$1 ~ /^\/dev\/sd[a-z][0-9]+$/ && $2 ~ /^\/media\/[A-Za-z0-9._-]+$/ && $3=="ext4" && $4 ~ /^rw,/ {print $2}' /proc/mounts)
[ "$#" = 1 ] || fail "Оставьте одну флешку ext4 с простой меткой, доступную для записи в /media."
usb=$1
dest=$usb/opt
[ ! -L "$dest" ] || fail "Каталог opt оказался ссылкой."
if [ -e "$dest" ]; then [ -d "$dest" ] || fail "opt не является каталогом."; fi
active=no
if grep -q ' /opt ' /proc/mounts; then
    [ -d "$dest" ] && [ "$(stat -c '%d:%i' "$dest")" = "$(stat -c '%d:%i' /opt)" ] || fail "/opt подключён с другого накопителя."
    active=yes
fi
saved(){
    [ -x "$1/bin/opkg" ] && [ -x "$1/sbin/cupsd" ] && [ -x "$1/sbin/avahi-daemon" ] &&
    [ -x "$1/lib/cups/filter/hp-m1132" ] && [ -x "$1/lib/cups/backend/hpguard" ] &&
    [ -x "$1/libexec/hp-m1132/foo2zjs-hp" ] && [ -x "$1/libexec/hp-m1132/hp-raster" ] &&
    [ -x "$1/etc/init.d/S42avahi-daemon" ] && [ -x "$1/etc/init.d/S60cupsd" ] &&
    [ -f "$1/etc/avahi/services/hp-m1132.service" ] && [ -s "$1/etc/cups/ppd/HP_M1132.ppd" ] &&
    [ ! -f "$1/share/cups/mime/cupsfilters-universal.convs" ] &&
    grep -q '^DeviceURI hpguard:/HP_M1132' "$1/etc/cups/printers.conf" &&
    grep -Fqx "Listen $host:631" "$1/etc/cups/cupsd.conf" &&
    grep -q '^PreserveJobHistory 900' "$1/etc/cups/cupsd.conf"
}
scan_ready(){
    [ -x "$1/etc/init.d/S65hp-airscan" ] &&
    { [ -f "$1/etc/avahi/services/hp-airscan.service" ] || [ -f "$1/etc/avahi/services/hp-airscan.service.offline" ]; } &&
    [ -x "$1/libexec/hp-airscan/hp-scan" ] && [ -x "$1/libexec/hp-airscan/hp-broker" ] &&
    [ -x "$1/libexec/hp-airscan/airscan" ] && [ -x "$1/libexec/hp-airscan/cjpeg" ]
}
scanned=no
if scan_ready "$dest"; then scanned=yes; fi
current=no
if saved "$dest"; then current=yes; fi
oldopt=$(nvram get optw_enable)
oldraw=$(nvram get rawd_enable)
hp_connected(){
    [ -c /dev/usb/lp0 ] || return 1
    for dev in /sys/bus/usb/devices/*; do
        [ -d "$dev:1.2" ] || continue
        [ "$(cat "$dev/idVendor" 2>/dev/null)" = 03f0 ] &&
        [ "$(cat "$dev/idProduct" 2>/dev/null)" = 042a ] && return 0
    done
    return 1
}
scanner_state(){
    if [ "$active" = yes ] && pidof airscan >/dev/null; then
        xml=$(wget -Y off -T 3 -qO- "http://$host:18132/eSCL/ScannerStatus" 2>/dev/null) || xml=
        case "$xml" in
            *'<pwg:State>Processing</pwg:State>'*) echo Processing; return ;;
            *'<pwg:State>Idle</pwg:State>'*) echo Idle; return ;;
            *'<pwg:State>Stopped</pwg:State>'*) echo Stopped; return ;;
        esac
    fi
    echo Unavailable
}
settings(){
    if [ "$oldopt" != 2 ] || [ "$oldraw" != 1 ]; then
        nvram set optw_enable=2 && nvram set rawd_enable=1 && nvram commit || {
            nvram set optw_enable="$oldopt"; nvram set rawd_enable="$oldraw"; return 1;
        }
    fi
}
case "$mode" in
check)
    connected=no
    if hp_connected; then connected=yes; fi
    state=$(scanner_state)
    ready=no
    queue=
    if [ "$active" = yes ] && [ "$current" = yes ] && pidof cupsd >/dev/null; then
        queue=$(LC_ALL=C /opt/bin/lpstat -p HP_M1132 -a HP_M1132 2>/dev/null) || queue=
    fi
    if [ "$connected" = yes ] && [ "$scanned" = yes ] && [ "$state" = Idle ] &&
       [ "$oldopt" = 2 ] && [ "$oldraw" = 1 ] && pidof p910nd >/dev/null &&
       pidof avahi-daemon >/dev/null && pidof hp-broker >/dev/null &&
       echo "$queue" | grep -q '^HP_M1132 accepting requests' &&
       echo "$queue" | grep -q '^printer HP_M1132 is idle'; then ready=yes; fi
    echo "Xiaomi Mi Mini  •  $usb  •  свободно $(df -k "$usb" | awk 'END{print int($4/1024)}') МБ"
    echo "ENTWARE=$active AIRPRINT=$current AIRSCAN=$scanned READY=$ready"
    watch_state=absent
    if [ "$active" = yes ] && [ -x /opt/etc/init.d/S90hp-watch ]; then
        watch_state=stopped
        if /opt/etc/init.d/S90hp-watch status >/dev/null; then watch_state=running; fi
    fi
    echo "WATCH=$watch_state"
    echo "Padavan  optw_enable=$oldopt  rawd_enable=$oldraw"
    echo "USB_HP=$connected SCANNER=$state"
    if [ "$connected" = no ]; then echo "Включите HP M1132 и проверьте USB-кабель."; fi
    if [ "$state" != Unavailable ]; then echo "AirScan  http://$host:18132/"; fi
    echo "${queue:-Очередь HP_M1132 недоступна.}"
    exit 0 ;;
reuse)
    [ "$current" = yes ] || fail "Нет сохранённого комплекта AirPrint."
    settings || fail "Не удалось записать параметры Padavan."
    echo "Файлы на флешке сохранены."; exit 0 ;;
plan|update)
    [ "$active" = yes ] && [ "$current" = yes ] && [ "$scanned" = yes ] ||
        fail "Нужен работающий комплект AirPrint и AirScan 2.x на этом адресе. Полная установка не запущена."
    for dep in bin/gs bin/lpstat lib/cups/backend/socket etc/init.d/rc.unslung; do
        [ -x "$dest/$dep" ] || fail "Отсутствует $dep. Проверьте Entware."
    done ;;
test|install) ;;
*) fail "Неизвестный режим." ;;
esac
space=180000
case "$mode" in plan|update) space=24000;; esac
[ "$(df -k "$usb" | awk 'END{print $4}')" -ge "$space" ] || fail "Освободите на флешке минимум $space КиБ."
check_idle(){
    if [ "$active" = yes ] && pidof cupsd >/dev/null; then
        jobs=$(/opt/bin/lpstat -o) || fail "Не удалось проверить очередь."
        [ -z "$jobs" ] || fail "Дождитесь окончания печати."
    fi
    if pidof hp-scan >/dev/null || [ "$(scanner_state)" = Processing ]; then
        fail "Дождитесь окончания сканирования."
    fi
}
# In-place updates never copy /opt itself, package databases or user settings.
hash_file(){
    digest=$(/usr/bin/openssl dgst -sha256 < "$1") || return 1
    echo "${digest##* }"
}
service_cmd(){ "$1" "$2" 8>&- 9>&- </dev/null; }
healthy_hp(){
    pidof cupsd >/dev/null && pidof avahi-daemon >/dev/null &&
    LC_ALL=C /opt/bin/lpstat -p HP_M1132 >/dev/null &&
    service_cmd "$scanner" status >/dev/null &&
    [ "$(scanner_state)" != Unavailable ]
}
free_hp(){
    check_idle
    healthy_hp || fail "Проверьте CUPS, Avahi и AirScan перед обновлением."
    # ScannerStatus hides other clients' pending files. Check the anonymous
    # spool file as well, including while a result is being downloaded.
    for web in $(pidof airscan); do
        opened=$(ls -l "/proc/$web/fd") || fail "Не удалось проверить результат сканирования."
        case "$opened" in *hp-airscan/scan-*) fail "Дождитесь получения скана.";; esac
    done
}
rollback_hp(){
    trap - EXIT INT TERM HUP
    set +e
    echo "Ошибка обновления. Восстанавливаю файлы из $copy" >&2
    failed=no
    if [ "$watch_change" = yes ] && [ -x "$watch" ]; then service_cmd "$watch" stop || failed=yes; fi
    if [ "$scan_change" = yes ]; then service_cmd "$scanner" stop || failed=yes; fi
    for rel in $changed; do
        if [ -f "$copy/$rel" ]; then
            cp -p "$copy/$rel" "$stage/restore" && mv -f "$stage/restore" "$dest/$rel" || failed=yes
        else
            rm -f "$dest/$rel" || failed=yes
        fi
    done
    if [ "$scan_change" = yes ]; then service_cmd "$scanner" start || failed=yes; fi
    if [ "$was_watching" = yes ] && [ "$watch_change" = yes ]; then service_cmd "$watch" start || failed=yes; fi
    healthy_hp || failed=yes
    if [ "$failed" = yes ]; then echo "Проверьте службы и копию $copy" >&2
    else echo "Предыдущая версия восстановлена." >&2; fi
    clean
    exit 1
}
update_hp(){
    scanner=$dest/etc/init.d/S65hp-airscan
    watch=$dest/etc/init.d/S90hp-watch
    changed= scan_change=no watch_change=no was_watching=no
    for rel in $managed; do
        dir=${rel%/*}
        while [ "$dir" != "$rel" ] && [ -n "$dir" ]; do
            [ -d "$dest/$dir" ] && [ ! -L "$dest/$dir" ] || fail "Проверьте каталог $dir."
            case "$dir" in */*) dir=${dir%/*};; *) break;; esac
        done
        [ ! -L "$dest/$rel" ] && [ -f "$d/$rel" ] && [ -x "$d/$rel" ] && [ ! -L "$d/$rel" ] || fail "Проверьте $rel."
        case "$rel" in etc/*|lib/cups/*) sh -n "$d/$rel";; esac
        if [ -e "$dest/$rel" ]; then
            [ -f "$dest/$rel" ] || fail "Необычный тип файла $rel."
            old=$(hash_file "$dest/$rel")
            new=$(hash_file "$d/$rel")
            if [ "$old" = "$new" ] && [ -x "$dest/$rel" ]; then continue; fi
        fi
        case "$rel" in
            etc/init.d/S90hp-watch) watch_change=yes;;
            libexec/hp-airscan/*|etc/init.d/S65hp-airscan) scan_change=yes;;
        esac
        changed="$changed $rel"
        echo "  /opt/$rel"
    done
    if [ -z "$changed" ]; then echo "Файлы HP актуальны."; fi
    if [ "$mode" = plan ]; then echo "Проверка завершена без изменений."; return 0; fi
    exec 9>>"$dest/var/run/hp-update.lock"
    attempts=0
    until flock -n 9; do
        [ "$attempts" -lt 15 ] || fail "Проверка служб не закончилась. Файлы не менялись."
        attempts=$((attempts+1))
        sleep 1
    done
    if [ -x "$watch" ] && service_cmd "$watch" status >/dev/null; then was_watching=yes; fi
    if [ -z "$changed" ]; then
        service_cmd "$watch" start || fail "Не удалось запустить наблюдатель."
        return 0
    fi
    free_hp
    copy="$usb/hp-backup-$(date +%Y%m%d-%H%M%S)-$$"
    mkdir "$copy"
    for rel in $changed; do
        if [ -e "$dest/$rel" ]; then
            mkdir -p "$copy/${rel%/*}"
            cp -p "$dest/$rel" "$copy/$rel"
        else
            echo "$rel" >> "$copy/added"
        fi
    done
    sync
    echo "Резервная копия $copy"
    free_hp
    trap rollback_hp EXIT
    if [ "$watch_change" = yes ] && [ "$was_watching" = yes ]; then service_cmd "$watch" stop; fi
    if [ "$scan_change" = yes ]; then service_cmd "$scanner" stop; fi
    for rel in $changed; do
        chmod 755 "$d/$rel"
        mv -f "$d/$rel" "$dest/$rel"
    done
    if [ "$scan_change" = yes ]; then service_cmd "$scanner" start; fi
    service_cmd "$watch" start
    service_cmd "$watch" status
    healthy_hp || fail "После обновления службы не ответили."
    sync
    trap clean EXIT
    echo "Файлы HP обновлены. Перезагрузка не нужна."
}
if [ "$mode" = install ] || [ "$mode" = update ]; then
    exec 8>>"$usb/.hp-install.lock"
    flock -n 8 || fail "Другая установка уже запущена."
    check_idle
fi
stage="$usb/.airprint-$$"
mkdir "$stage" || fail "Не удалось создать временную папку."
backup="$usb/opt.before-AirPrint-$(date +%Y%m%d-%H%M%S)-$$"
moved=no
clean(){
    if [ "$moved" = yes ] && [ ! -e "$dest" ]; then mv "$backup" "$dest" || echo "Старый каталог сохранён в $backup" >&2; fi
    rm -rf "$stage"
}
trap clean EXIT
trap 'exit 1' INT TERM HUP
echo "Получаю архив по SSH…"
cat > "$stage/opt.tgz"
actual=$(/usr/bin/openssl dgst -sha256 < "$stage/opt.tgz")
[ "${actual##* }" = "$expected" ] || fail "Контрольная сумма не совпала."
echo "Проверка SHA-256 прошла. Распаковываю в отдельную папку…"
d=$stage/opt
mkdir "$d"
chmod 755 "$d"
case "$mode" in
plan|update)
    managed='libexec/hp-airscan/airscan libexec/hp-airscan/hp-broker libexec/hp-airscan/hp-scan
libexec/hp-m1132/hp-raster libexec/hp-m1132/foo2zjs-hp
lib/cups/filter/hp-m1132 lib/cups/backend/hpguard etc/init.d/S65hp-airscan etc/init.d/S90hp-watch'
    # Do not import macOS owner IDs into executable files on the router.
    (umask 022; cd "$d"; /bin/tar xzof "$stage/opt.tgz" $managed
        for rel in $managed; do
            [ -f "$rel" ] && [ ! -L "$rel" ] || exit 1
            chown 0:0 "$rel"
        done)
    update_hp
    exit 0 ;;
esac
(umask 022; cd "$d"; /bin/tar xzf "$stage/opt.tgz")
for file in etc/cups/cupsd.conf etc/cups/printers.conf etc/avahi/services/hp-m1132.service etc/init.d/S60cupsd etc/avahi/services/hp-airscan.service; do
    sed -i "s/@IP@/$host/g; s/@NET@/$network/g; s/@UUID@/$uuid/g" "$d/$file"
done
for f in group passwd shadow shells; do ln -s "/etc/$f" "$d/etc/$f"; done
chown nobody:nogroup "$d/var/run/avahi-daemon" "$d/var/run/cups/certs" "$d/var/spool/hp-m1132"
chown 0:99 "$d/var/spool/cups" "$d/var/spool/cups/tmp" "$d/var/cache/cups"
chmod 1770 "$d/var/spool/cups/tmp"
chmod 1777 "$d/tmp"
chmod 700 "$d/var/spool/hp-m1132"
scan_ready "$d" && saved "$d" || fail "Не прошла проверка комплекта."
for f in bin/gs bin/grep lib/cups/backend/socket lib/cups/backend/hpguard etc/init.d/rc.unslung; do
    [ -x "$d/$f" ] || [ -L "$d/$f" ] || fail "Нет $f"
done
for f in lib/cups/backend/hpguard lib/cups/filter/hp-m1132 etc/init.d/S60cupsd etc/init.d/S65hp-airscan etc/init.d/S90hp-watch; do sh -n "$d/$f"; done
echo "Проверены AirScan, драйвер HP, CUPS, Avahi, очередь и защита от дублей."
if [ "$mode" = test ]; then echo "Пробная распаковка прошла. Активный opt и настройки не изменены."; exit 0; fi
check_idle
[ ! -e "$backup" ] && [ ! -L "$backup" ] || fail "Имя резервной копии занято."
if [ -d "$dest" ]; then
    moved=yes
    mv "$dest" "$backup"
    echo "Старый каталог сохранён в $backup"
fi
mv "$d" "$dest"
moved=no
settings || fail "Файлы установлены. Включите Entware и RAW 9100 вручную."
sync
echo "AirPrint и AirScan установлены на флешку."
