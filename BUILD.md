# Сборка и состав комплекта

## Восстановление установщика из репозитория

В Git хранятся 13 последовательных частей одного файла. Скачайте [ZIP репозитория](https://github.com/clustev/xiaomi-m1132/archive/refs/heads/main.zip) или клонируйте его. В корне распакованного проекта на Mac выполните команды ниже. Для этой операции интернет уже не нужен.

```bash
cat bundle/part-?? > AirPrint-HP-M1132.command
shasum -a 256 -c SHA256SUMS
bash ./AirPrint-HP-M1132.command --verify
```

Контрольную сумму проверяйте до запуска. Получившийся файл можно перенести на другой Mac. При запуске через `bash` выставлять бит исполнения не требуется.

## Изменение конфигурации

В начале файла находится скрипт Bash. Далее идёт gzip-архив с деревом Entware для MIPS little-endian. [Локальная часть](installer/mac.sh) запрашивает адрес и устанавливает парольное соединение SSH. [Скрипт на роутере](installer/router.sh) проверяет совместимость, распаковывает комплект, подставляет адрес, сеть и UUID. Значения `@IP@`, `@NET@` и `@UUID@` в [шаблонах](config/) должны оставаться до установки.

Для пересборки нужен Python 3.9 или новее. Используйте собранный на предыдущем шаге файл как базу. Сначала сохраните его копию. Сборщик заменяет файлы из `config/` и обновляет сумму.

```bash
cp AirPrint-HP-M1132.command build-base.command
python3 installer/build.py build-base.command
python3 tests/check.py
python3 tests/swap.py
python3 tests/guard.py
python3 tests/update.py
bash ./AirPrint-HP-M1132.command --verify
```

`tests/check.py` проверяет заголовок, шаблоны, контрольную сумму и исключения из архива. `tests/swap.py` моделирует пустой носитель, существующий каталог и ошибку перемещения. `tests/update.py` проверяет обновление, откат, занятые службы, блокировку и интервалы восстановления без обращения к роутеру. Перечень файлов обновления задаётся в `managed` внутри `installer/router.sh`. Сборщик подставляет тот же перечень в локальный сценарий. Новая служба `S90hp-watch` добавляется и при сборке со старым базовым архивом. Для проверки на Mi Mini без активации используйте режим `--test`.

## Драйверы

Для необязательной кросс-компиляции установите Zig 0.14.1 и добавьте `zig` в PATH. Запустите `sh driver/build.sh`, затем повторите шаг пересборки. Сборщик подхватит файлы из `build/`.

- [hp-raster.c](driver/hp-raster.c) построчно преобразует Apple Raster в PBM. Очередь объявляет монохромный W8 с разрешением 300 и 600 dpi.
- [foo2zjs](driver/foo2zjs/) создаёт ZjStream для HP. Сетевой вариант происходит из [HP M1132 Driver для macOS](https://github.com/clustev/HP-M1132-MacOS-ARM-driver), снимок `6e6f083b235b`. В нём убраны пять PJL-запросов состояния для одностороннего RAW-соединения. Исходники включают JBIG Маркуса Куна. См. [COPYING](driver/foo2zjs/COPYING) и [GPL v2](driver/foo2zjs/GPL-2.0.txt).
- [hpguard](config/lib/cups/backend/hpguard) сравнивает имя пользователя и данные потока после первых 160 байт, где меняется время PJL. Он помнит только последний результат. Отсутствие повторной передачи не гарантирует, что физическая печать была успешной.

## AirScan

В сборке с диагностикой команда `hp-scan status` читает только `GET /DevMgmt/ProductStatusDyn.xml` через HP EWS на USB-интерфейсе 1. Сервер разбирает HTTP и XML без прав администратора. В браузер и CUPS попадают только сообщения из локальной таблицы. Запрос состояния и сканирование используют общий канал с последовательным доступом. Проверку сообщений очереди без физической печати выполняет `tests/guard.py`. Изменённые программы нужно пересобрать перед упаковкой.

В каталоге [scanner](scanner/) находятся [драйвер USB](scanner/scan.c), [процесс для доступа к USB](scanner/broker.c) и [HTTP-сервер eSCL](scanner/main.go). Сервер и веб-форма написаны на Go без внешних модулей. Для пересборки этих трёх файлов нужны Zig 0.14.1 и Go 1.24.13. Запустите `sh scanner/build.sh`, затем `python3 installer/build.py`. В составе образа также есть `cjpeg` из Entware `libjpeg-turbo-utils 3.1.1-2`. Он использует библиотеку JPEG из основной системы.

Описание протокола и исходные проекты для сверки · [M1132 USB scan protocol](https://github.com/F1f0mp4/m1132-scan/blob/main/PROTOCOL.md) · [M1132 для Apple Silicon](https://github.com/tema-mazy/apple-silicon-hp-mf1132) · [HP M1132 Driver для macOS](https://github.com/clustev/HP-M1132-MacOS-ARM-driver) · [libjpeg-turbo](https://github.com/libjpeg-turbo/libjpeg-turbo/tree/3.1.1).

Проверки на устройстве выполняйте с пустым стеклом или листом без личных данных. Самостоятельная команда `/opt/libexec/hp-airscan/hp-scan probe` читает настройки по USB. Запускайте её только при свободном сканере. Команда не сканирует и не печатает.

## Сторонние компоненты

[Список версий](packages.txt) получен из базы opkg. Базовые бинарные пакеты взяты из [Entware mipselsf-k3.4](https://bin.entware.net/mipselsf-k3.4/). Сборка использует готовый снимок этих пакетов. Скрипт пересборки не компилирует весь дистрибутив и не обновляет его через интернет.

Исходники и рецепты сборки поставщиков · [Entware](https://github.com/Entware/Entware) · [пакеты Entware](https://github.com/Entware/packages) · [CUPS 2.2.12](https://github.com/apple/cups/tree/v2.2.12) · [cups-filters](https://github.com/OpenPrinting/cups-filters) · [Ghostscript](https://github.com/ArtifexSoftware/ghostpdl) · [Avahi](https://github.com/avahi/avahi). Сторонние компоненты сохраняют собственные лицензии.

В этой конфигурации CUPS маршрутизирует PDF, JPEG и URF напрямую в фильтр HP. Исходный файл `cupsfilters-universal.convs` сохранён как `/opt/etc/hp-m1132/cupsfilters-universal.convs.original`. После обновления пакетов проверьте, не появился ли он снова в `/opt/share/cups/mime`. Если загрузилась лишняя конвертация, проверьте отправку PDF и URF в тестовой очереди перед продолжением печати.
