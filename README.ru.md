# Media Sanitizer

[English](README.md) | **Русский**

Локальная утилита для очистки метаданных и конвертации изображений, видео, аудио и PDF. Все файлы обрабатываются на вашем компьютере.

## Установка

Скачайте установщик для своей платформы со страницы [GitHub Releases](https://github.com/SoftMonger/media-sanitizer/releases/latest).

### Windows

Скачайте и запустите `Media-Sanitizer-Setup-x64.exe` или `Media-Sanitizer-Setup-arm64.exe`. Мастер установки установит UI и консольный API, добавит ярлык в меню «Пуск» и предложит запустить приложение после установки. Права администратора не нужны. Так как установщик не подписан сертификатом, Windows может показать предупреждение SmartScreen.

В Windows ARM64 используется встроенный x64 FFmpeg через эмуляцию Windows 11.

### Ubuntu и Debian

Скачайте `.deb` для своей архитектуры (`amd64` или `arm64`). Откройте пакет в системном установщике программ и нажмите **Установить** либо выполните:

```sh
sudo apt install ./media-sanitizer_VERSION_ARCH.deb
```

Пакет устанавливает приложение и CLI, а также добавляет ярлык в меню приложений. Установка загруженного пакета требует стандартного подтверждения системы.

## Возможности

- Удаление EXIF, GPS, XMP, свойств PDF и тегов аудио/видео.
- Конвертация изображений в JPG, PNG, WebP или PDF с опциональным сжатием.
- Конвертация видео в MP4, WebM, GIF, MP3 или WAV.
- Конвертация аудио в MP3, WAV, OGG или FLAC.
- Оптимизация и разделение PDF, извлечение встроенных изображений.
- Несколько файлов, перетаскивание и выбор папки в браузерах на Chromium.
- Работа локально: файлы не отправляются на удалённый сервер.

## Запуск и консольный API

Приложение открывает локальный интерфейс в обычной вкладке браузера. В Windows оно устанавливается в папку пользователя; в Ubuntu/Debian запускайте через ярлык **Media Sanitizer**.

Отдельный CLI устанавливается вместе с приложением:

```powershell
$api = "$env:LOCALAPPDATA\Programs\Media Sanitizer\media-sanitizer-api.exe"
& $api -operation convert -input .\photo.jpg -target webp
& $api -operation clean -input .\video.mp4 -output-dir .\cleaned
& $api -operation pdf-split -input .\document.pdf
```

В Linux используйте `media-sanitizer-api` с теми же параметрами. CLI выводит путь к результату в JSON; ошибки отправляются в stderr с ненулевым кодом завершения.

## Сборка и тестирование исходников

Требуется Go 1.26 или новее. Статический FFmpeg при сборке необязателен; если он есть, положите его сюда:

- Windows: `internal/ffmpeg/ffmpeg.exe`
- Linux: `internal/ffmpeg/ffmpeg-linux`

Если FFmpeg не был встроен при сборке, приложение ищет `ffmpeg.exe` (Windows) или `ffmpeg` (Linux) рядом с исполняемым файлом, затем в `PATH`. Перед запуском установите FFmpeg в одно из этих мест.

Из корня репозитория запустите эти команды для проверки и сборки приложения и CLI:

```powershell
go test ./...
go build -o .\media-sanitizer.exe .
go build -o .\media-sanitizer-api.exe .\cmd\api
```

В Linux используйте соответствующие команды:

```sh
go test ./...
go build -o ./media-sanitizer .
go build -o ./media-sanitizer-api ./cmd/api
```

Если FFmpeg для целевой ОС присутствует, Go встроит его в исполняемый файл. Workflow релиза автоматически скачивает FFmpeg и собирает установщики.

## Лицензия

FFmpeg — отдельный компонент со своей конфигурацией и лицензией. Проверьте условия лицензии используемой сборки FFmpeg перед её распространением.
