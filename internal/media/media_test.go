package media

import (
	"archive/zip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConversionOutputExtByCategory(t *testing.T) {
	tests := []struct {
		name     string
		inputExt string
		target   string
		wantExt  string
		wantErr  bool
	}{
		{name: "TIFF to PDF", inputExt: ".tiff", target: "pdf", wantExt: ".pdf"},
		{name: "BMP to WebP", inputExt: ".bmp", target: "webp", wantExt: ".webp"},
		{name: "video to GIF", inputExt: ".mkv", target: "gif", wantExt: ".gif"},
		{name: "audio to FLAC", inputExt: ".m4a", target: "flac", wantExt: ".flac"},
		{name: "reject audio to GIF", inputExt: ".mp3", target: "gif", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := conversionOutputExt(tt.inputExt, tt.target)
			if (err != nil) != tt.wantErr {
				t.Fatalf("conversionOutputExt() error = %v, wantErr %t", err, tt.wantErr)
			}
			if got != tt.wantExt {
				t.Fatalf("conversionOutputExt() = %q, want %q", got, tt.wantExt)
			}
		})
	}
}

func TestConvertedFilenameAvoidsOverwritingSameFormat(t *testing.T) {
	if got, want := convertedFilename("image", ".jpg", ".jpg"), "image_converted.jpg"; got != want {
		t.Fatalf("same-format filename = %q, want %q", got, want)
	}
	if got, want := convertedFilename("image", ".png", ".webp"), "image.webp"; got != want {
		t.Fatalf("changed-format filename = %q, want %q", got, want)
	}
}

func TestPNGCompressionOptionUsesLosslessCompressionLevels(t *testing.T) {
	const input, output = "input.png", "output.png"
	normal := imageConversionArgs(input, output, "png", false)
	compressed := imageConversionArgs(input, output, "png", true)
	if normal[len(normal)-4] != "-compression_level" || normal[len(normal)-3] != "6" {
		t.Fatalf("default PNG conversion should use level 6: %v", normal)
	}
	if compressed[len(compressed)-4] != "-compression_level" || compressed[len(compressed)-3] != "9" {
		t.Fatalf("compressed PNG conversion should use lossless level 9: %v", compressed)
	}
}

func TestGIFConversionBoundsFrameSizeAndMuxingQueue(t *testing.T) {
	args, err := mediaConversionArgs("input.mp4", "output.gif", "gif", true)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	for _, expected := range []string{
		"-max_muxing_queue_size 1024",
		"scale=480:-1:flags=lanczos",
		"fps=15",
		"palettegen=max_colors=128:stats_mode=single",
		"-filter_complex_threads 2",
		"-threads 2",
	} {
		if !strings.Contains(joined, expected) {
			t.Errorf("GIF arguments %q do not contain %q", joined, expected)
		}
	}
}

func TestZipDirectoryContainsGeneratedFiles(t *testing.T) {
	root := t.TempDir()
	sourceDir := filepath.Join(root, "pages")
	if err := os.Mkdir(sourceDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sourceDir, "input_page_1.pdf"), []byte("page"), 0600); err != nil {
		t.Fatal(err)
	}
	outputPath := filepath.Join(root, "pages.zip")
	if err := zipDirectory(outputPath, sourceDir); err != nil {
		t.Fatal(err)
	}

	reader, err := zip.OpenReader(outputPath)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	if len(reader.File) != 1 || reader.File[0].Name != "input_page_1.pdf" {
		t.Fatalf("unexpected ZIP entries: %#v", reader.File)
	}
	file, err := reader.File[0].Open()
	if err != nil {
		t.Fatal(err)
	}
	content, readErr := io.ReadAll(file)
	closeErr := file.Close()
	if readErr != nil || closeErr != nil {
		t.Fatalf("read ZIP member: %v", errors.Join(readErr, closeErr))
	}
	if string(content) != "page" {
		t.Fatalf("ZIP member content = %q, want %q", content, "page")
	}
}

func TestZipDirectoryRejectsEmptyOutput(t *testing.T) {
	root := t.TempDir()
	sourceDir := filepath.Join(root, "empty")
	if err := os.Mkdir(sourceDir, 0700); err != nil {
		t.Fatal(err)
	}
	outputPath := filepath.Join(root, "empty.zip")
	if err := zipDirectory(outputPath, sourceDir); err == nil {
		t.Fatal("expected an error for an empty PDF output directory")
	}
	if _, err := os.Stat(outputPath); !os.IsNotExist(err) {
		t.Fatalf("empty ZIP output should be removed, stat error = %v", err)
	}
}
