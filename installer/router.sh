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
    [ -x "$1/etc/init.d/S65hp-airscan" ] && [ -f "$1/etc/avahi/services/hp-airscan.service" ] &&
    [ -x "$1/libexec/hp-airscan/hp-scan" ] && [ -x "$1/libexec/hp-airscan/hp-broker" ] &&
    [ -x "$1/libexec/hp-airscan/airscan" ] && [ -x "$1/libexec/hp-airscan/cjpeg" ]
}
scanned=no
if scan_ready "$dest"; then scanned=yes; fi
current=no
if saved "$dest"; then current=yes; fi
oldopt=$(nvram get optw_enable)
oldraw=$(nvram get rawd_enable)
ready=no
if [ "$active" = yes ] && [ "$current" = yes ] && [ "$oldopt" = 2 ] && [ "$oldraw" = 1 ] && pidof cupsd >/dev/null && pidof avahi-daemon >/dev/null; then ready=yes; fi
settings(){
    if [ "$oldopt" != 2 ] || [ "$oldraw" != 1 ]; then
        nvram set optw_enable=2 && nvram set rawd_enable=1 && nvram commit || {
            nvram set optw_enable="$oldopt"; nvram set rawd_enable="$oldraw"; return 1;
        }
    fi
}
case "$mode" in
check)
    echo "Xiaomi Mi Mini  •  $usb  •  свободно $(df -k "$usb" | awk 'END{print int($4/1024)}') МБ"
    echo "ENTWARE=$active AIRPRINT=$current AIRSCAN=$scanned READY=$ready"
    echo "Padavan  optw_enable=$oldopt  rawd_enable=$oldraw"
    if [ -c /dev/usb/lp0 ]; then echo "Принтер подключён по USB."; else echo "USB-принтер сейчас не подключён или выключен."; fi
    if [ "$scanned" = yes ] && pidof airscan >/dev/null; then echo "Служба AirScan запущена на http://$host:18132/"; fi
    if [ "$ready" = yes ]; then
        PATH=/opt/bin:/opt/sbin:$PATH /opt/bin/lpstat -p HP_M1132 -a HP_M1132 || echo "Проверьте очередь CUPS."
    fi
    exit 0 ;;
reuse)
    [ "$current" = yes ] || fail "Нет сохранённого комплекта AirPrint."
    settings || fail "Не удалось записать параметры Padavan."
    echo "Файлы на флешке сохранены."; exit 0 ;;
test|install) ;;
*) fail "Неизвестный режим." ;;
esac
[ "$(df -k "$usb" | awk 'END{print $4}')" -ge 180000 ] || fail "Освободите на флешке минимум 180 МБ."
if [ "$mode" = install ] && [ "$active" = yes ] && [ -x /opt/bin/lpstat ] && pidof cupsd >/dev/null; then
    jobs=$(/opt/bin/lpstat -o) || fail "Не удалось проверить очередь."
    [ -z "$jobs" ] || fail "Дождитесь окончания печати."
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
for f in lib/cups/backend/hpguard lib/cups/filter/hp-m1132 etc/init.d/S60cupsd etc/init.d/S65hp-airscan; do sh -n "$d/$f"; done
echo "Проверены AirScan, драйвер HP, CUPS, Avahi, очередь и защита от дублей."
if [ "$mode" = test ]; then echo "Пробная распаковка прошла. Активный opt и настройки не изменены."; exit 0; fi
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
