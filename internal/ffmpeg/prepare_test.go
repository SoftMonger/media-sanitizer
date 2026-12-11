package ffmpeg

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestPrepareUsesEmbeddedBinary(t *testing.T) {
	name := ffmpegExecutableName()
	path, cleanup, err := prepare([]byte("embedded"), name, 0700, runtime.GOOS != "windows")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "embedded" {
		t.Fatalf("embedded binary = %q, want %q", data, "embedded")
	}
}

func TestPrepareFallsBackToPathWhenBinaryIsEmpty(t *testing.T) {
	name := ffmpegExecutableName()
	searchPath := t.TempDir()
	expectedPath := filepath.Join(searchPath, name)
	if err := os.WriteFile(expectedPath, []byte("ffmpeg"), 0700); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(expectedPath, 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", searchPath)

	path, cleanup, err := prepare(nil, name, 0700, runtime.GOOS != "windows")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if path != expectedPath {
		t.Fatalf("fallback path = %q, want %q", path, expectedPath)
	}
}

func TestFindFFmpegBesideApplication(t *testing.T) {
	name := ffmpegExecutableName()
	dir := t.TempDir()
	executablePath := filepath.Join(dir, "media-sanitizer")
	ffmpegPath := filepath.Join(dir, name)
	if err := os.WriteFile(ffmpegPath, []byte("ffmpeg"), 0700); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(ffmpegPath, 0700); err != nil {
			t.Fatal(err)
		}
	}

	got, err := findFFmpeg(name, executablePath)
	if err != nil {
		t.Fatal(err)
	}
	if got != ffmpegPath {
		t.Fatalf("adjacent FFmpeg path = %q, want %q", got, ffmpegPath)
	}
}

func ffmpegExecutableName() string {
	if runtime.GOOS == "windows" {
		return "ffmpeg.exe"
	}
	return "ffmpeg"
}
