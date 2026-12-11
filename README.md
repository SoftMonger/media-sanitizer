# Media Sanitizer

**English** | [Русский](README.ru.md)

A local desktop utility for cleaning media metadata and converting images, video, audio, and PDF files. Processing stays on your computer.

## Install

Download the installer for your platform from [GitHub Releases](https://github.com/SoftMonger/media-sanitizer/releases/latest).

### Windows

Download and run `Media-Sanitizer-Setup-x64.exe` or `Media-Sanitizer-Setup-arm64.exe`. The setup wizard installs the UI and command-line API, adds a Start Menu shortcut, and can launch the app when setup finishes. No administrator access is required. Since the installer is not code-signed, Windows may show a SmartScreen warning.

Windows ARM64 uses the included x64 FFmpeg under Windows 11 x64 emulation.

### Ubuntu and Debian

Download the `.deb` matching your CPU (`amd64` or `arm64`). Open it in the system software installer and choose **Install**, or run:

```sh
sudo apt install ./media-sanitizer_VERSION_ARCH.deb
```

The package installs the app and CLI and adds a desktop launcher. Installing a downloaded package requires your normal system confirmation.

## Features

- Removes EXIF, GPS, XMP, PDF properties, and audio/video tags.
- Converts images to JPG, PNG, WebP, or PDF, with optional compression.
- Converts video to MP4, WebM, GIF, MP3, or WAV.
- Converts audio to MP3, WAV, OGG, or FLAC.
- Optimizes and splits PDFs and extracts embedded images.
- Supports multiple files, drag-and-drop, and folder selection in Chromium-based browsers.
- Runs locally; files are not uploaded to a remote service.

## Run and command-line API

The desktop app opens its local interface in a regular browser tab. On Windows, it is installed under your user profile; on Ubuntu/Debian, use the **Media Sanitizer** desktop launcher.

The separate CLI is installed alongside the UI:

```powershell
$api = "$env:LOCALAPPDATA\Programs\Media Sanitizer\media-sanitizer-api.exe"
& $api -operation convert -input .\photo.jpg -target webp
& $api -operation clean -input .\video.mp4 -output-dir .\cleaned
& $api -operation pdf-split -input .\document.pdf
```

On Linux, use `media-sanitizer-api` with the same options. It prints a JSON result path; errors go to stderr with a non-zero exit code.

## Build and test from source

Requires Go 1.26 or newer. A static FFmpeg binary is optional at build time; when available, place it at:

- Windows: `internal/ffmpeg/ffmpeg.exe`
- Linux: `internal/ffmpeg/ffmpeg-linux`

If FFmpeg was not embedded, the app looks for `ffmpeg.exe` (Windows) or `ffmpeg` (Linux) beside the built executable, then on `PATH`. Install FFmpeg in one of those locations before running the app.

From the repository root, run the following commands to test and build the desktop app and CLI:

```powershell
go test ./...
go build -o .\media-sanitizer.exe .
go build -o .\media-sanitizer-api.exe .\cmd\api
```

On Linux, build the matching executables with:

```sh
go test ./...
go build -o ./media-sanitizer .
go build -o ./media-sanitizer-api ./cmd/api
```

When the target binary is present, Go embeds it into each executable. The release workflow downloads FFmpeg and builds the installers.

## License

FFmpeg is a separate component with its own configuration and license. Check the licensing terms of the FFmpeg build you redistribute.
