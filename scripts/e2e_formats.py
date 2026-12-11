#!/usr/bin/env python3
"""Exercise every media conversion through the running Media Sanitizer API."""

import argparse
import os
import shutil
import subprocess
import tempfile
import urllib.error
import urllib.request
import uuid
from pathlib import Path


IMAGE_INPUTS = ("jpg", "jpeg", "png", "webp", "bmp", "tif", "tiff")
VIDEO_INPUTS = ("mp4", "mkv", "mov", "avi", "webm", "m4v")
AUDIO_INPUTS = ("mp3", "wav", "ogg", "flac", "m4a", "aac", "opus")
IMAGE_OUTPUTS = ("jpg", "png", "webp", "pdf")
VIDEO_OUTPUTS = ("mp4", "webm", "gif", "mp3", "wav")
AUDIO_OUTPUTS = ("mp3", "wav", "ogg", "flac")

MAGIC = {
    "jpg": (0, b"\xff\xd8\xff"),
    "jpeg": (0, b"\xff\xd8\xff"),
    "png": (0, b"\x89PNG\r\n\x1a\n"),
    "webp": (8, b"WEBP"),
    "bmp": (0, b"BM"),
    "tif": (0, b"II*\x00"),
    "tiff": (0, b"II*\x00"),
    "pdf": (0, b"%PDF-"),
    "mp4": (4, b"ftyp"),
    "m4a": (4, b"ftyp"),
    "m4v": (4, b"ftyp"),
    "mov": (4, b"ftyp"),
    "webm": (0, b"\x1a\x45\xdf\xa3"),
    "mkv": (0, b"\x1a\x45\xdf\xa3"),
    "avi": (0, b"RIFF"),
    "gif": (0, b"GIF8"),
    "mp3": (0, b"ID3"),
    "wav": (0, b"RIFF"),
    "ogg": (0, b"OggS"),
    "flac": (0, b"fLaC"),
    "aac": (0, b"\xff\xf1"),
    "opus": (0, b"OggS"),
    "zip": (0, b"PK\x03\x04"),
}


def run(command):
    subprocess.run(command, check=True, stdout=subprocess.DEVNULL)


def generate_fixtures(directory, ffmpeg):
    fixtures = {}
    for extension in IMAGE_INPUTS:
        path = directory / ("fixture." + extension)
        run([
            ffmpeg, "-nostdin", "-v", "error", "-f", "lavfi", "-i",
            "color=c=red:s=32x24:d=0.2", "-frames:v", "1", "-y", str(path),
        ])
        fixtures[extension] = path

    for extension in VIDEO_INPUTS:
        path = directory / ("fixture." + extension)
        command = [
            ffmpeg, "-nostdin", "-v", "error", "-f", "lavfi", "-i",
            "testsrc2=size=96x64:rate=10:duration=0.6", "-f", "lavfi",
            "-i", "sine=frequency=440:sample_rate=44100:duration=0.6",
            "-t", "0.6",
        ]
        if extension == "webm":
            command += ["-c:v", "libvpx-vp9", "-deadline", "realtime", "-cpu-used", "8",
                        "-c:a", "libopus"]
        elif extension == "avi":
            command += ["-c:v", "mpeg4", "-c:a", "libmp3lame"]
        else:
            command += ["-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac"]
        command += ["-y", str(path)]
        run(command)
        fixtures[extension] = path

    for extension in AUDIO_INPUTS:
        path = directory / ("fixture." + extension)
        codec = {
            "mp3": "libmp3lame",
            "wav": "pcm_s16le",
            "ogg": "libvorbis",
            "flac": "flac",
            "m4a": "aac",
            "aac": "aac",
            "opus": "libopus",
        }[extension]
        run([
            ffmpeg, "-nostdin", "-v", "error", "-f", "lavfi", "-i",
            "sine=frequency=660:sample_rate=44100:duration=0.6", "-t", "0.6",
            "-c:a", codec, "-y", str(path),
        ])
        fixtures[extension] = path
    return fixtures


def multipart_body(filename, file_data, operation, target="", compress=False):
    boundary = "----MediaSanitizer" + uuid.uuid4().hex
    chunks = []
    fields = (("operation", operation), ("target", target), ("compress", str(compress).lower()))
    for field, value in fields:
        chunks.extend((
            ("--" + boundary + "\r\n").encode(),
            ('Content-Disposition: form-data; name="' + field + '"\r\n\r\n').encode(),
            value.encode(),
            b"\r\n",
        ))
    chunks.extend((
        ("--" + boundary + "\r\n").encode(),
        ('Content-Disposition: form-data; name="file"; filename="' + filename + '"\r\n').encode("utf-8"),
        b"Content-Type: application/octet-stream\r\n\r\n",
        file_data,
        b"\r\n",
        ("--" + boundary + "--\r\n").encode(),
    ))
    return b"".join(chunks), "multipart/form-data; boundary=" + boundary


def post_file(base_url, path, operation, target=""):
    data, content_type = multipart_body(path.name, path.read_bytes(), operation, target)
    request = urllib.request.Request(
        base_url.rstrip("/") + "/api/process",
        data=data,
        headers={
            "Content-Type": content_type,
            "Origin": base_url.rstrip("/"),
        },
        method="POST",
    )
    try:
        with urllib.request.urlopen(request, timeout=180) as response:
            return response.status, response.read(), dict(response.headers)
    except urllib.error.HTTPError as error:
        return error.code, error.read(), dict(error.headers)


def assert_signature(data, extension):
    if extension == "mp3":
        if data.startswith(b"ID3") or (
            len(data) >= 2 and data[0] == 0xff and data[1] & 0xe0 == 0xe0
        ):
            return
        raise AssertionError("bad .mp3 magic: " + repr(data[:16]))
    if extension in ("avi", "wav"):
        expected = b"AVI " if extension == "avi" else b"WAVE"
        if len(data) >= 12 and data[:4] == b"RIFF" and data[8:12] == expected:
            return
        raise AssertionError("bad ." + extension + " header: " + repr(data[:16]))
    offset, expected = MAGIC[extension]
    if len(data) < offset + len(expected) or data[offset:offset + len(expected)] != expected:
        raise AssertionError(
            "bad ." + extension + " magic: " + repr(data[:16])
        )


def temporary_jobs():
    root = Path(tempfile.gettempdir())
    jobs = []
    for directory in root.glob("media-sanitizer-*"):
        if directory.is_dir():
            try:
                jobs.extend(str(path) for path in directory.glob("job-*"))
            except OSError:
                jobs.append(str(directory) + " (cannot inspect)")
    return jobs


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--url", default=os.environ.get(
        "MEDIA_SANITIZER_URL", "http://127.0.0.1:55925"))
    parser.add_argument("--ffmpeg", default=os.environ.get("FFMPEG") or shutil.which("ffmpeg"))
    args = parser.parse_args()
    if not args.ffmpeg:
        parser.error("ffmpeg is required (set --ffmpeg or FFMPEG)")

    passed = 0
    failures = []
    cleanup_failures = set()

    def check(name, path, operation, target="", expected_extension=None, expected_status=200):
        nonlocal passed
        try:
            status, body, _ = post_file(args.url, path, operation, target)
            if status != expected_status:
                raise AssertionError(
                    "HTTP " + str(status) + ", expected " + str(expected_status)
                    + "; body=" + body[:240].decode("utf-8", "replace")
                )
            if expected_status == 200:
                if not body:
                    raise AssertionError("successful response has an empty body")
                if expected_extension:
                    assert_signature(body, expected_extension)
            passed += 1
        except Exception as error:  # Keep the run going to report every failing conversion.
            failures.append((name, str(error)))
        leftovers = temporary_jobs()
        if leftovers:
            cleanup_failures.update(leftovers)

    ffmpeg = str(Path(args.ffmpeg))
    with tempfile.TemporaryDirectory(prefix="media-sanitizer-e2e-") as work:
        directory = Path(work)
        fixtures = generate_fixtures(directory, ffmpeg)

        for extension in IMAGE_INPUTS:
            for target in IMAGE_OUTPUTS:
                output = "jpg" if target == "jpg" else target
                check(extension + " -> " + target, fixtures[extension],
                      "convert", target, output)
        pdf_status, pdf_data, _ = post_file(
            args.url, fixtures["png"], "convert", "pdf")
        if pdf_status != 200 or not pdf_data:
            failures.append(("PNG -> PDF fixture", "HTTP " + str(pdf_status)))
            pdf_path = directory / "fixture.pdf"
            pdf_path.write_bytes(b"")
        else:
            try:
                assert_signature(pdf_data, "pdf")
            except AssertionError as error:
                failures.append(("PNG -> PDF fixture", str(error)))
            pdf_path = directory / "fixture.pdf"
            pdf_path.write_bytes(pdf_data)
        if pdf_status == 200:
            passed += 1

        for extension in VIDEO_INPUTS:
            for target in VIDEO_OUTPUTS:
                check(extension + " -> " + target, fixtures[extension],
                      "convert", target, target)
        for extension in AUDIO_INPUTS:
            for target in AUDIO_OUTPUTS:
                check(extension + " -> " + target, fixtures[extension],
                      "convert", target, target)

        for operation, output_extension in (
            ("pdf-optimize", "pdf"),
            ("pdf-split", "zip"),
            ("pdf-extract-images", "zip"),
        ):
            check("PDF " + operation, pdf_path, operation,
                  expected_extension=output_extension)

        cleanable = ("jpg", "jpeg", "png", "webp", "bmp") + VIDEO_INPUTS + AUDIO_INPUTS
        for extension in cleanable:
            check("clean " + extension, fixtures[extension], "clean",
                  expected_extension=extension)
        check("clean PDF", pdf_path, "clean", expected_extension="pdf")

        unicode_path = directory / "тестовое имя.png"
        shutil.copyfile(fixtures["png"], unicode_path)
        check("unicode and spaces filename", unicode_path, "convert", "jpg", "jpg")

        empty_path = directory / "empty.png"
        empty_path.write_bytes(b"")
        check("zero-byte input rejected", empty_path, "convert", "jpg",
              expected_status=422)
        disguised_path = directory / "text masquerading as PNG.png"
        disguised_path.write_text("plain text, not an image", encoding="utf-8")
        check("text disguised as PNG rejected", disguised_path, "convert", "jpg",
              expected_status=422)
        check("unsupported image -> audio pair rejected", fixtures["png"],
              "convert", "mp3", expected_status=422)

    leftovers = temporary_jobs()
    if leftovers:
        cleanup_failures.update(leftovers)

    total = passed + len(failures)
    print("E2E API report: " + str(passed) + "/" + str(total) + " passed")
    print("Conversions exercised: "
          + str(len(IMAGE_INPUTS) * len(IMAGE_OUTPUTS) + len(VIDEO_INPUTS) * len(VIDEO_OUTPUTS)
                + len(AUDIO_INPUTS) * len(AUDIO_OUTPUTS)))
    print("Additional checks: PDF actions, metadata cleaning, malformed inputs, Unicode filename.")
    if cleanup_failures:
        failures.append(("temporary-file cleanup", "; ".join(sorted(cleanup_failures))))
    else:
        print("Temporary request directories: cleaned after all responses")
    if failures:
        print("Failures:")
        for name, message in failures:
            print("  FAIL " + name + ": " + message)
        return 1
    print("All checks passed.")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
