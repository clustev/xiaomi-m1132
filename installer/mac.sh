#!/bin/bash
# AirPrint recovery • Xiaomi Mi Mini • Padavan 3.4.3.9 • HP LaserJet M1132
set -euo pipefail
export PATH=/usr/bin:/bin:/usr/sbin:/sbin
umask 077
host=${2:-}
bytes=@SIZE@
expected=@HASH@
mode=${1:-menu}
case "$mode" in
--help|-h)
    echo "Запуск без аргументов открывает меню. --verify проверяет файл, --check IP проверяет роутер, --test IP выполняет пробную распаковку на USB без установки."
    echo "--plan IP покажет изменения. --update IP обновит только файлы HP в работающем комплекте 2.x и включит восстановление служб."
    echo "После сброса сначала верните Wi-Fi клиента (apcli0, частная сеть /24), включите SSH и подключите одну флешку ext4. Сеть и DHCP этот файл не меняет."
    exit 0 ;;
menu|--test|--check|--verify|--plan|--update) ;;
*) echo "Справка — $0 --help"; exit 2 ;;
esac
payload(){ /usr/bin/tail -c "$bytes" "$0"; }
echo "HP LaserJet M1132  •  AirPrint + AirScan 2.0.6 для Xiaomi Mi Mini"
echo "Проверяю целостность встроенного архива…"
digest=$(payload | /usr/bin/shasum -a 256)
[ "${digest%% *}" = "$expected" ] || { echo "Файл повреждён. Используйте исходную копию."; exit 1; }
if [ "$mode" = --verify ]; then payload | /usr/bin/tar -tzf - >/dev/null; echo "Архив исправен."; exit 0; fi
echo "Нужны Padavan 3.4.3.9, подключение через apcli0, частная сеть /24, SSH и одна флешка ext4."
if [ -z "$host" ]; then read -r -p "IPv4 роутера > " host; fi
if ! printf '%s\n' "$host" | awk -F '[.]' '
  NR != 1 || NF != 4 { exit 1 }
  {for(i=1;i<=4;i++) if ($i !~ /^(0|[1-9][0-9]?[0-9]?)$/ || $i>255) exit 1}
  $4==0 || $4==255 { exit 1 }
  !($1==10 || ($1==172 && $2>=16 && $2<=31) || ($1==192 && $2==168)) {exit 1}
'; then echo "Нужен частный IPv4-адрес, например 192.168.1.200."; exit 1; fi
uuid=$(/usr/bin/uuidgen | tr '[:upper:]' '[:lower:]')
echo "Введите пароль в запросе SSH. Символы пароля не отображаются."
tmp=$(mktemp -d /tmp/hp-restore.XXXXXXXX)
who=admin
cleanup(){
    if [ -S "$tmp/link" ]; then /usr/bin/ssh -S "$tmp/link" -O exit "$who@$host" >/dev/null 2>&1 || :; fi
    rm -f "$tmp/link"
    rm -rf "$tmp/files" "$tmp/hp.tgz"
    rmdir "$tmp" 2>/dev/null || :
}
trap cleanup EXIT
trap 'exit 1' INT TERM HUP
if [ "$mode" = menu ]; then
    read -r -p "Логин SSH [admin] > " user
    who=${user:-admin}
    [[ "$who" =~ ^[a-zA-Z0-9_][a-zA-Z0-9_.-]*$ ]] || { echo "Проверьте логин."; exit 1; }
fi
IFS= read -r -d '' remote <<'PADAVAN_SCRIPT' || :
@REMOTE@
PADAVAN_SCRIPT
# Dropbear on Padavan limits the length of an SSH command. Keep stdin
# exclusively for the verified tarball, including when reusing the connection.
packed=$(printf '%s\n' "$remote" | /usr/bin/gzip -c | /usr/bin/openssl base64)
runrouter(){
    /usr/bin/ssh -T -S "$tmp/link" -o ControlMaster=auto -o ControlPersist=90s -o ConnectTimeout=10 -o ServerAliveInterval=15 -o StrictHostKeyChecking=ask -o PubkeyAuthentication=no -o PreferredAuthentications=password,keyboard-interactive -o UpdateHostKeys=no -o ForwardAgent=no -o ClearAllForwardings=yes "$who@$host" "mode=$1
expected=$expected
host=$host
uuid=$uuid
export mode expected host uuid
script=\$(printf '%s\\n' '$packed' | /usr/bin/openssl base64 -d | /bin/gzip -dc) || exit 1
[ -n \"\$script\" ] || exit 1
exec /bin/sh -c \"\$script\""
}
send_update(){
    # This list is taken from the router's fixed allowlist at build time.
    members='@HPFILES@'
    mkdir "$tmp/files"
    export COPYFILE_DISABLE=1
    payload | /usr/bin/tar -xzf - -C "$tmp/files" $members
    /usr/bin/tar --format ustar -czf "$tmp/hp.tgz" -C "$tmp/files" $members
    digest=$(/usr/bin/shasum -a 256 < "$tmp/hp.tgz")
    expected=${digest%% *}
    runrouter "$1" < "$tmp/hp.tgz"
}
report=$(runrouter check </dev/null)
printf '%s\n' "$report"
case "$mode" in
--check) exit 0 ;;
--test) payload | runrouter test; exit 0 ;;
--plan|--update) send_update "${mode#--}"; exit 0 ;;
esac
echo
if [[ "$report" == *"READY=yes"* ]]; then echo "Принтер и сканер готовы. Для выхода нажмите Enter."; fi
echo "Enter — выйти без изменений"
echo "1 — включить автозапуск Entware и RAW 9100, сохранив установленный комплект"
echo "При полной установке все устройства в этой подсети /24 получат доступ к сканированию по HTTP без пароля."
echo "2 — развернуть AirPrint + AirScan на флешке и включить автозапуск и RAW 9100"
echo "3 — пробная распаковка без изменения работающей системы"
echo "4 — обновить только файлы HP и включить восстановление служб, сохранив Entware и настройки"
echo "5 — показать список изменений без установки"
read -r -p "Ваш выбор > " action
case "$action" in
1)
    [[ "$report" == *"AIRPRINT=yes"* ]] || { echo "Комплект не найден. Для новой флешки нужен пункт 2."; exit 1; }
    [[ "$report" == *"AIRSCAN=yes"* ]] || echo "На флешке нет AirScan. Пункт 1 восстановит только печать."
    runrouter reuse </dev/null ;;
2)
    echo "Текущий opt, включая другие программы Entware, будет перемещён в opt.before-AirPrint-… на той же флешке."
    echo "Новая копия станет активной после перезагрузки. Содержимое других папок сохранится."
    read -r -p "Для установки введите УСТАНОВИТЬ или INSTALL > " sure
    case "$sure" in УСТАНОВИТЬ|установить|INSTALL) ;; *) echo "Отменено."; exit 0;; esac
    payload | runrouter install ;;
3) payload | runrouter test; exit 0 ;;
4) send_update update; exit 0 ;;
5) send_update plan; exit 0 ;;
*) exit 0 ;;
esac
if [[ "$action" == 2 || "$report" == *"AIRSCAN=yes"* ]]; then
    echo "После запуска сканирование будет доступно для всей локальной сети /24 без пароля и шифрования."
fi
echo "Перезагрузите Xiaomi через веб-интерфейс с подключёнными флешкой и HP."
echo "После загрузки снова запустите файл для проверки. На iPhone выбирайте HP LaserJet M1132."
exit 0
