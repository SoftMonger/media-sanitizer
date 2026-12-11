# Media Sanitizer

Локальная портативная утилита для очистки метаданных и конвертации медиа. Интерфейс встроен в Go-бинарник; файлы обрабатываются на этом компьютере.

## Возможности

- Очистка EXIF, GPS, XMP и других вспомогательных сегментов JPG, PNG и WebP без перекодирования изображения.
- Удаление полей свойств PDF через pdfcpu.
- Удаление тегов аудио и видео через FFmpeg без перекодирования.
- Конвертация JPG, PNG, WebP, BMP и TIFF в JPG, PNG, WebP или PDF; опциональная оптимизация размера изображения.
- Конвертация видео в MP4 (H.264), WebM или GIF, а также извлечение аудио в MP3/WAV.
- Конвертация аудио в MP3 (320k), WAV, OGG или FLAC.
- PDF: оптимизация, разделение на страницы и извлечение встроенных изображений через pdfcpu.
- Выбор нескольких файлов перетаскиванием. В Chromium/Edge можно выбрать папку, чтобы записать обработанные копии в нее же.
- Только loopback HTTP на случайном порту; временные данные и извлеченный FFmpeg удаляются при штатном завершении.

## Сборка из исходников

Требуется Go 1.26 или новее. Для локальной сборки сначала положите соответствующий статический FFmpeg в каталог `internal/ffmpeg/`:

- Windows: `internal/ffmpeg/ffmpeg.exe`
- Linux: `internal/ffmpeg/ffmpeg`

Файлы намеренно исключены из Git через `.gitignore`. Пустые локальные placeholders позволяют проверить компиляцию, но не подходят для реальной обработки. FFmpeg должен быть собран для целевой ОС и архитектуры; для Windows ARM64 используется x64-версия FFmpeg под эмуляцией Windows 11.

```powershell
go mod tidy
$env:CGO_ENABLED = "0"
$env:GOOS = "windows"
go build -trimpath -o dist\media-sanitizer.exe .
```

Для Linux (например, из Linux или WSL):

```sh
go mod tidy
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o dist/media-sanitizer .
```

`go:embed` встраивает именно бинарник FFmpeg для целевой ОС. Сборка Windows использует статический `ffmpeg.exe` из `internal/ffmpeg/ffmpeg.exe`, а Linux — `internal/ffmpeg/ffmpeg`. Сборка релиза скачивает и подготавливает оба FFmpeg автоматически.

## Тестирование

```sh
go test -v ./...
```

Интеграционный тест сам создает медиафайлы и многостраничный PDF во временной папке, проверяет очистку метаданных, конвертации, целостность результатов и выводит замеры времени и памяти Go runtime для каждого сценария.

Для сквозной проверки API всех поддерживаемых форматов запустите приложение, затем выполните:

```powershell
python scripts\e2e_formats.py --url http://127.0.0.1:PORT
```

Скрипт использует FFmpeg из `PATH` (или переменную `FFMPEG`), генерирует тестовые файлы, проверяет все пары конвертации, PDF-действия, очистку метаданных, ошибочные запросы и удаление временных каталогов.

## Запуск

Запустите собранный бинарник. Утилита выбирает свободный порт на `127.0.0.1`, открывает Chrome/Edge/Chromium/Brave в оконном режиме приложения (если найден) и завершает сервер после закрытия приложения или потери heartbeat.

Обработка работает локально, без отправки файлов в сеть. Выберите действие отдельно для каждого файла; расширение результата меняется на целевое, а при конвертации в тот же формат добавляется `_converted`. При выборе папки результаты сохраняются рядом с оригиналами, не перезаписывая их; для отдельных файлов браузер скачивает результат.

## Консольный API

Отдельный бинарник `media-sanitizer-api.exe` выполняет операцию без запуска UI и печатает JSON с путем к результату. Если `-output-dir` не задан, файл сохраняется рядом с исходником.

```powershell
media-sanitizer-api.exe -operation convert -input .\photo.jpg -target webp
media-sanitizer-api.exe -operation clean -input .\video.mp4 -output-dir .\cleaned
media-sanitizer-api.exe -operation pdf-split -input .\document.pdf
```

Для сборки CLI из исходников после подготовки FFmpeg выполните:

```powershell
go build -trimpath -o dist\media-sanitizer-api.exe .\cmd\api
```

## Релизы GitHub

Публикация автоматизирована workflow `.github/workflows/release.yml`: отправьте тег вида `v1.0.0`. Workflow скачает FFmpeg, запустит тесты и подготовит Windows-приложения `.exe` для x64 и ARM64, ZIP-пакеты с UI и CLI, Debian-пакеты `.deb` для amd64 и arm64, а также Windows-установщик, который сам выбирает архитектуру. Исходный код GitHub добавляет автоматически.

На Windows скачайте и запустите `.exe` для своей архитектуры. Для установки UI и CLI используйте `install-windows.ps1` в PowerShell или распакуйте соответствующий ZIP. Установщик размещает файлы в `%LOCALAPPDATA%\Programs\Media Sanitizer`. На Ubuntu/Debian скачайте `.deb` своей архитектуры и установите командой `sudo apt install ./media-sanitizer_VERSION_ARCH.deb`. Windows ARM64 использует x64-версию FFmpeg через эмуляцию Windows 11.

Установщик также можно запустить из исходного кода, указав владельца и имя репозитория:

```powershell
.\scripts\install.ps1 -Repository owner/repository
```

## Лицензирование

FFmpeg — отдельный компонент со своей конфигурацией и лицензией; перед публикацией бинарников проверьте лицензионные требования используемой сборки FFmpeg.

---

# Media Sanitizer (English)

A portable local utility for removing media metadata and converting media. The UI is embedded in the Go executable; files are processed on your computer.

## Features

- Removes EXIF, GPS, XMP, and other auxiliary JPG, PNG, and WebP chunks without re-encoding image data.
- Removes PDF document properties using pdfcpu.
- Strips audio/video tags with FFmpeg stream copy (no re-encoding).
- Converts JPG, PNG, WebP, BMP, and TIFF to JPG, PNG, WebP, or PDF, with optional image-size optimization.
- Converts video to MP4 (H.264), WebM, or GIF, and extracts audio as MP3/WAV.
- Converts audio to MP3 (320k), WAV, OGG, or FLAC.
- PDF optimization, page splitting, and embedded-image extraction through pdfcpu.
- Multi-file drag and drop. Chromium/Edge can select a folder and save outputs beside the originals.
- Loopback-only HTTP server on a random port; temporary uploads and extracted FFmpeg are removed at shutdown.

## Build from source

Go 1.26 or newer is required. For a local build, place a static FFmpeg binary in `internal/ffmpeg/`:

- Windows: `internal/ffmpeg/ffmpeg.exe`
- Linux: `internal/ffmpeg/ffmpeg`

These binaries are intentionally excluded from Git. Empty local placeholders allow compile checks only; they cannot process media. Use an FFmpeg build for the target OS and architecture; the Linux executable must be static and executable. Windows ARM64 packages use x64 FFmpeg through Windows 11 x64 emulation.

```sh
go mod tidy
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -o dist/media-sanitizer.exe .
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o dist/media-sanitizer .
```

The `go:embed` directives include the FFmpeg binary for the selected target OS. The release workflow downloads and prepares both FFmpeg builds automatically.

## Testing

```sh
go test -v ./...
```

The integration test creates media fixtures and a multi-page PDF in a temporary directory, exercises metadata cleanup and conversions, validates outputs, and reports elapsed time and Go runtime memory samples for each scenario.

For an end-to-end API check of all supported formats, start the application and run:

```powershell
python scripts\e2e_formats.py --url http://127.0.0.1:PORT
```

The script uses FFmpeg from `PATH` (or `FFMPEG`), generates fixtures, checks every conversion pair, PDF operations, metadata cleaning, invalid requests, and temporary-directory cleanup.

## Run

Start the executable. It binds a random free port on `127.0.0.1`, opens Chrome/Edge/Chromium/Brave in app-window mode when available, and shuts down after the app window closes or its heartbeat expires.

Processing is local; files are never uploaded to a remote service. Choose an action per file. Outputs use the target extension; converting to the same format adds `_converted`. Selecting a folder saves outputs beside the originals without overwriting them; individual file selections download the result through the browser.

## Headless CLI

The separate `media-sanitizer-api.exe` runs an operation without opening the UI and writes a JSON result path to stdout. If `-output-dir` is omitted, the output is saved beside the input file.

```powershell
media-sanitizer-api.exe -operation convert -input .\photo.jpg -target webp
media-sanitizer-api.exe -operation clean -input .\video.mp4 -output-dir .\cleaned
media-sanitizer-api.exe -operation pdf-split -input .\document.pdf
```

Build the CLI from source after preparing FFmpeg:

```powershell
go build -trimpath -o dist\media-sanitizer-api.exe .\cmd\api
```

The CLI writes JSON to stdout; failures go to stderr with a non-zero exit code. Supported operations: `clean`, `convert`, `pdf-optimize`, `pdf-split`, and `pdf-extract-images`.

## GitHub releases

The `.github/workflows/release.yml` workflow runs on tags matching `v*`. It downloads FFmpeg, runs tests, and publishes Windows `.exe` applications for x64 and ARM64, ZIP packages with the UI and CLI, Debian `.deb` packages for amd64 and arm64, and a Windows installer script that selects the matching architecture. GitHub automatically provides source archives.

On Windows, download and run the `.exe` for your architecture. To install both the UI and CLI, run `install-windows.ps1` in PowerShell or extract the matching ZIP. The installer places files under `%LOCALAPPDATA%\Programs\Media Sanitizer`. On Ubuntu/Debian, download the matching `.deb` and run `sudo apt install ./media-sanitizer_VERSION_ARCH.deb`. Windows ARM64 uses x64 FFmpeg through Windows 11 x64 emulation.

You can also run the installer from a source checkout by specifying the repository slug:

```powershell
.\scripts\install.ps1 -Repository owner/repository
```

## Licensing

FFmpeg is a separate component with its own build configuration and license; verify the licensing requirements for the FFmpeg build you redistribute.
