package media

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"

	"media-sanitizer/internal/ffmpeg"
)

const integrationMetadataMarker = "MEDIA_SANITIZER_INTEGRATION_METADATA"

type integrationCase struct {
	name      string
	input     string
	operation Operation
	target    string
	compress  bool
	validate  func(string) error
}

type integrationMetrics struct {
	duration    time.Duration
	heapBefore  uint64
	sysBefore   uint64
	heapPeak    uint64
	sysPeak     uint64
	outputBytes int64
	err         error
}

func TestIntegrationMediaOperations(t *testing.T) {
	root := t.TempDir()
	ffmpegPath, cleanupFFmpeg, err := ffmpeg.Prepare()
	if err != nil {
		t.Fatalf("prepare embedded ffmpeg: %v", err)
	}
	defer cleanupFFmpeg()

	inputs := generateIntegrationInputs(t, root, ffmpegPath)
	cases := integrationCases(inputs, ffmpegPath)
	metrics := make([]integrationMetrics, 0, len(cases))

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			outputDir := filepath.Join(root, "output-"+strings.NewReplacer("/", "-", " ", "-").Replace(tc.name))
			if err := os.Mkdir(outputDir, 0700); err != nil {
				t.Fatalf("create output directory: %v", err)
			}
			metrics = append(metrics, runMeasuredIntegrationCase(t, tc, outputDir, ffmpegPath))
		})
	}

	t.Log("Integration diagnostics (Go runtime allocation samples; child-process RAM is not included):")
	t.Logf("%-31s | %-4s | %10s | %12s | %12s | %12s",
		"Format / operation", "Status", "Time", "Peak Heap MB", "Peak Sys MB", "Output bytes")
	for i, tc := range cases {
		m := metrics[i]
		status := "OK"
		if m.err != nil {
			status = "FAIL"
		}
		t.Logf("%-31s | %-4s | %10s | %12.2f | %12.2f | %12d",
			tc.name, status, m.duration.Round(time.Millisecond),
			bytesToMiB(m.heapPeak), bytesToMiB(m.sysPeak), m.outputBytes)
		t.Logf("  baseline HeapAlloc=%s Sys=%s; peak delta HeapAlloc=%s Sys=%s",
			formatMiB(m.heapBefore), formatMiB(m.sysBefore),
			formatMiB(m.heapPeak-m.heapBefore), formatMiB(m.sysPeak-m.sysBefore))
		if m.err != nil {
			t.Logf("  diagnostic: %v", m.err)
		}
	}
}

func integrationCases(inputs map[string]string, ffmpegPath string) []integrationCase {
	validateFFmpeg := func(path string) error { return validateWithFFmpeg(ffmpegPath, path) }
	validatePDF := func(path string) error {
		return api.ValidateFile(context.Background(), path, model.NewDefaultConfiguration(), nil)
	}
	validateImageArchive := func(path string) error {
		return validateZIPContents(path, func(name, extracted string) error {
			if err := validateWithFFmpeg(ffmpegPath, extracted); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
			return nil
		})
	}
	validatePDFArchive := func(path string) error {
		return validateZIPContents(path, func(name, extracted string) error {
			if !strings.EqualFold(filepath.Ext(name), ".pdf") {
				return fmt.Errorf("unexpected split output %q", name)
			}
			if err := api.ValidateFile(context.Background(), extracted, model.NewDefaultConfiguration(), nil); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
			return nil
		})
	}
	pdfMetadataRemoved := func(path string) error {
		info, err := readPDFInfo(path)
		if err != nil {
			return err
		}
		if info.Author != "" || info.Title != "" || info.Creator != "" || len(info.Properties) != 0 {
			return fmt.Errorf("PDF metadata remains: Author=%q Title=%q Creator=%q Properties=%v",
				info.Author, info.Title, info.Creator, info.Properties)
		}
		return nil
	}
	byteMarkerRemoved := func(path string) error {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if bytes.Contains(data, []byte(integrationMetadataMarker)) {
			return fmt.Errorf("metadata marker %q remains", integrationMetadataMarker)
		}
		return nil
	}

	cases := []integrationCase{
		{name: "clean JPEG metadata", input: inputs["jpg"], operation: OperationClean, validate: validateFFmpeg},
		{name: "clean PNG metadata", input: inputs["png"], operation: OperationClean, validate: validateFFmpeg},
		{name: "clean PDF metadata", input: inputs["pdf"], operation: OperationClean, validate: validatePDF},
		{name: "clean MP4 metadata", input: inputs["mp4"], operation: OperationClean, validate: validateFFmpeg},
		{name: "clean MP3 metadata", input: inputs["mp3"], operation: OperationClean, validate: validateFFmpeg},
		{name: "JPG to JPG", input: inputs["jpg"], operation: OperationConvert, target: "jpg", validate: validateFFmpeg},
		{name: "JPG to PNG", input: inputs["jpg"], operation: OperationConvert, target: "png", validate: validateFFmpeg},
		{name: "JPG to WebP", input: inputs["jpg"], operation: OperationConvert, target: "webp", validate: validateFFmpeg},
		{name: "JPG to PDF", input: inputs["jpg"], operation: OperationConvert, target: "pdf", validate: validatePDF},
		{name: "JPG compression", input: inputs["jpg"], operation: OperationConvert, target: "jpg", compress: true, validate: validateFFmpeg},
		{name: "WebP compression", input: inputs["png"], operation: OperationConvert, target: "webp", compress: true, validate: validateFFmpeg},
		{name: "PNG to JPG", input: inputs["png"], operation: OperationConvert, target: "jpg", validate: validateFFmpeg},
		{name: "PNG to PNG", input: inputs["png"], operation: OperationConvert, target: "png", validate: validateFFmpeg},
		{name: "PNG to WebP", input: inputs["png"], operation: OperationConvert, target: "webp", validate: validateFFmpeg},
		{name: "PNG to PDF", input: inputs["png"], operation: OperationConvert, target: "pdf", validate: validatePDF},
		{name: "PNG compression", input: inputs["png"], operation: OperationConvert, target: "png", compress: true, validate: validateFFmpeg},
		{name: "MP4 to MP4", input: inputs["mp4"], operation: OperationConvert, target: "mp4", validate: validateFFmpeg},
		{name: "MP4 to WebM", input: inputs["mp4"], operation: OperationConvert, target: "webm", validate: validateFFmpeg},
		{name: "MP4 to GIF", input: inputs["mp4"], operation: OperationConvert, target: "gif", validate: validateFFmpeg},
		{name: "MP4 to MP3", input: inputs["mp4"], operation: OperationConvert, target: "mp3", validate: validateFFmpeg},
		{name: "MP4 to WAV", input: inputs["mp4"], operation: OperationConvert, target: "wav", validate: validateFFmpeg},
		{name: "MP3 to MP3", input: inputs["mp3"], operation: OperationConvert, target: "mp3", validate: validateFFmpeg},
		{name: "MP3 to WAV", input: inputs["mp3"], operation: OperationConvert, target: "wav", validate: validateFFmpeg},
		{name: "MP3 to OGG", input: inputs["mp3"], operation: OperationConvert, target: "ogg", validate: validateFFmpeg},
		{name: "MP3 to FLAC", input: inputs["mp3"], operation: OperationConvert, target: "flac", validate: validateFFmpeg},
		{name: "PDF optimization", input: inputs["pdf"], operation: OperationPDFOptimize, validate: validatePDF},
		{name: "PDF splitting", input: inputs["pdf"], operation: OperationPDFSplit, validate: validatePDFArchive},
		{name: "PDF image extraction", input: inputs["pdf"], operation: OperationPDFExtractImages, validate: validateImageArchive},
	}

	cases[0].validate = chainValidation(cases[0].validate, byteMarkerRemoved)
	cases[1].validate = chainValidation(cases[1].validate, byteMarkerRemoved)
	cases[2].validate = chainValidation(cases[2].validate, pdfMetadataRemoved)
	cases[3].validate = chainValidation(cases[3].validate, byteMarkerRemoved)
	cases[4].validate = chainValidation(cases[4].validate, byteMarkerRemoved)
	return cases
}

func generateIntegrationInputs(t *testing.T, root, ffmpegPath string) map[string]string {
	t.Helper()
	jpg := filepath.Join(root, "sample.jpg")
	png := filepath.Join(root, "sample.png")
	mp4 := filepath.Join(root, "sample.mp4")
	mp3 := filepath.Join(root, "sample.mp3")
	pdf := filepath.Join(root, "sample.pdf")

	runGeneratorFFmpeg(t, ffmpegPath,
		"-f", "lavfi", "-i", "color=c=red:s=640x480:d=1",
		"-frames:v", "1", "-y", jpg)
	runGeneratorFFmpeg(t, ffmpegPath,
		"-f", "lavfi", "-i", "color=c=blue:s=640x480:d=1",
		"-frames:v", "1", "-y", png)
	injectJPEGMetadata(t, jpg, integrationMetadataMarker)
	injectPNGMetadata(t, png, integrationMetadataMarker)

	runGeneratorFFmpeg(t, ffmpegPath,
		"-f", "lavfi", "-i", "testsrc2=size=640x480:rate=24:duration=3",
		"-f", "lavfi", "-i", "sine=frequency=1000:sample_rate=44100:duration=3",
		"-t", "3", "-c:v", "libx264", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-metadata", "title="+integrationMetadataMarker,
		"-y", mp4)
	runGeneratorFFmpeg(t, ffmpegPath,
		"-f", "lavfi", "-i", "sine=frequency=880:sample_rate=44100:duration=3",
		"-t", "3", "-c:a", "libmp3lame", "-b:a", "128k",
		"-metadata", "title="+integrationMetadataMarker, "-y", mp3)
	for _, path := range []string{jpg, png, mp4, mp3} {
		if err := requireMetadataMarker(path); err != nil {
			t.Fatalf("generated source %s is missing metadata: %v", filepath.Base(path), err)
		}
	}

	if err := api.ImportImagesFile(context.Background(), []string{jpg, png}, pdf, api.DefaultImportConfig(), model.NewDefaultConfiguration()); err != nil {
		t.Fatalf("generate multi-page PDF: %v", err)
	}
	if err := api.AddPropertiesFile(context.Background(), pdf, pdf, map[string]string{
		"Author":  "Integration Test Author",
		"Title":   "Integration Test Document",
		"Creator": "Media Sanitizer Integration Test",
	}, model.NewDefaultConfiguration()); err != nil {
		t.Fatalf("add PDF metadata: %v", err)
	}
	info, err := readPDFInfo(pdf)
	if err != nil {
		t.Fatalf("inspect generated PDF: %v", err)
	}
	if info.PageCount < 2 || info.Author == "" || info.Title == "" || info.Creator == "" {
		t.Fatalf("generated PDF is missing pages or metadata: pages=%d author=%q title=%q creator=%q",
			info.PageCount, info.Author, info.Title, info.Creator)
	}
	for _, path := range []string{jpg, png, mp4, mp3} {
		if err := validateWithFFmpeg(ffmpegPath, path); err != nil {
			t.Fatalf("generated source %s is invalid: %v", filepath.Base(path), err)
		}
	}
	videoInfo, err := ffmpegMediaInfo(ffmpegPath, mp4)
	if err != nil {
		t.Fatalf("inspect generated video: %v", err)
	}
	for _, expected := range []string{"Duration: 00:00:03.00", "640x480", "24 fps", "Audio: aac"} {
		if !strings.Contains(videoInfo, expected) {
			t.Fatalf("generated video is missing %q in FFmpeg stream info:\n%s", expected, videoInfo)
		}
	}
	audioInfo, err := ffmpegMediaInfo(ffmpegPath, mp3)
	if err != nil {
		t.Fatalf("inspect generated audio: %v", err)
	}
	if !strings.Contains(audioInfo, "Duration: 00:00:03") || !strings.Contains(audioInfo, "Audio: mp3") {
		t.Fatalf("generated MP3 does not have the requested duration/audio stream:\n%s", audioInfo)
	}
	for _, path := range []string{jpg, png} {
		file, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		config, _, decodeErr := image.DecodeConfig(file)
		closeErr := file.Close()
		if err := errors.Join(decodeErr, closeErr); err != nil {
			t.Fatalf("decode generated image %s: %v", filepath.Base(path), err)
		}
		if config.Width != 640 || config.Height != 480 {
			t.Fatalf("generated image dimensions = %dx%d, want 640x480", config.Width, config.Height)
		}
	}
	if err := api.ValidateFile(context.Background(), pdf, model.NewDefaultConfiguration(), nil); err != nil {
		t.Fatalf("generated PDF is invalid: %v", err)
	}
	return map[string]string{"jpg": jpg, "png": png, "mp4": mp4, "mp3": mp3, "pdf": pdf}
}

func runMeasuredIntegrationCase(t *testing.T, tc integrationCase, outputDir, ffmpegPath string) integrationMetrics {
	t.Helper()
	runtime.GC()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)
	metrics := integrationMetrics{
		heapBefore: before.HeapAlloc,
		sysBefore:  before.Sys,
		heapPeak:   before.HeapAlloc,
		sysPeak:    before.Sys,
	}

	stopSampling := make(chan struct{})
	samplingDone := make(chan struct{})
	go func() {
		defer close(samplingDone)
		ticker := time.NewTicker(time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				updateMemoryPeak(&metrics)
			case <-stopSampling:
				updateMemoryPeak(&metrics)
				return
			}
		}
	}()

	start := time.Now()
	result, processErr := Process(context.Background(), ffmpegPath, tc.input, filepath.Base(tc.input),
		outputDir, tc.operation, tc.target, tc.compress)
	if processErr == nil {
		processErr = validateOutput(result.Path, tc.validate)
		if processErr == nil {
			var info os.FileInfo
			info, processErr = os.Stat(result.Path)
			if processErr == nil {
				metrics.outputBytes = info.Size()
				if info.Size() == 0 {
					processErr = fmt.Errorf("output file is empty: %s", result.Path)
				}
			}
		}
	}
	metrics.duration = time.Since(start)
	close(stopSampling)
	<-samplingDone
	metrics.err = processErr
	if processErr != nil {
		t.Errorf("scenario failed: %v", processErr)
	}
	return metrics
}

func updateMemoryPeak(metrics *integrationMetrics) {
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	if stats.HeapAlloc > metrics.heapPeak {
		metrics.heapPeak = stats.HeapAlloc
	}
	if stats.Sys > metrics.sysPeak {
		metrics.sysPeak = stats.Sys
	}
}

func validateOutput(path string, validate func(string) error) error {
	if path == "" {
		return fmt.Errorf("operation returned an empty output path")
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("stat output: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 {
		return fmt.Errorf("output is not a non-empty regular file: %s", path)
	}
	if validate != nil {
		if err := validate(path); err != nil {
			return fmt.Errorf("validate output: %w", err)
		}
	}
	return nil
}

func validateWithFFmpeg(ffmpegPath, path string) error {
	cmd := exec.Command(ffmpegPath, "-nostdin", "-v", "error", "-i", path, "-f", "null", "-")
	var stderr limitedDiagnosticBuffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("ffmpeg validation: %w: %s", err, stderr.String())
	}
	return nil
}

func ffmpegMediaInfo(ffmpegPath, path string) (string, error) {
	cmd := exec.Command(ffmpegPath, "-nostdin", "-hide_banner", "-v", "info", "-i", path, "-f", "null", "-")
	var stderr limitedDiagnosticBuffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return stderr.String(), fmt.Errorf("ffmpeg inspect: %w", err)
	}
	return stderr.String(), nil
}

type limitedDiagnosticBuffer struct {
	bytes.Buffer
}

func (b *limitedDiagnosticBuffer) Write(p []byte) (int, error) {
	const maxDiagnosticBytes = 16 << 10
	remaining := maxDiagnosticBytes - b.Len()
	if remaining <= 0 {
		return len(p), nil
	}
	if len(p) > remaining {
		_, _ = b.Buffer.Write(p[:remaining])
		return len(p), nil
	}
	return b.Buffer.Write(p)
}

func validateZIPContents(path string, validate func(string, string) error) error {
	reader, err := zip.OpenReader(path)
	if err != nil {
		return fmt.Errorf("open output archive: %w", err)
	}
	defer reader.Close()
	if len(reader.File) == 0 {
		return fmt.Errorf("archive contains no files")
	}
	extractDir, err := os.MkdirTemp(filepath.Dir(path), "validate-archive-*")
	if err != nil {
		return fmt.Errorf("create archive validation directory: %w", err)
	}
	defer os.RemoveAll(extractDir)

	for _, entry := range reader.File {
		if entry.FileInfo().IsDir() {
			continue
		}
		if !entry.Mode().IsRegular() {
			return fmt.Errorf("archive entry is not a regular file: %s", entry.Name)
		}
		extracted := filepath.Join(extractDir, filepath.Base(entry.Name))
		source, err := entry.Open()
		if err != nil {
			return fmt.Errorf("open archive entry %s: %w", entry.Name, err)
		}
		output, err := os.Create(extracted)
		if err != nil {
			_ = source.Close()
			return fmt.Errorf("create extracted entry: %w", err)
		}
		_, copyErr := io.Copy(output, source)
		closeSourceErr := source.Close()
		closeOutputErr := output.Close()
		if err := errors.Join(copyErr, closeSourceErr, closeOutputErr); err != nil {
			return fmt.Errorf("extract archive entry %s: %w", entry.Name, err)
		}
		if err := validate(entry.Name, extracted); err != nil {
			return err
		}
	}
	return nil
}

func chainValidation(validators ...func(string) error) func(string) error {
	return func(path string) error {
		for _, validate := range validators {
			if err := validate(path); err != nil {
				return err
			}
		}
		return nil
	}
}

func readPDFInfo(path string) (*pdfcpu.PDFInfo, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return api.PDFInfo(context.Background(), file, filepath.Base(path), nil, false, model.NewDefaultConfiguration())
}

func requireMetadataMarker(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if !bytes.Contains(data, []byte(integrationMetadataMarker)) {
		return fmt.Errorf("metadata marker %q not found", integrationMetadataMarker)
	}
	return nil
}

func injectJPEGMetadata(t *testing.T, path, marker string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) < 2 || data[0] != 0xff || data[1] != 0xd8 {
		t.Fatalf("generated JPEG has an invalid signature")
	}
	tiff := []byte{'I', 'I', 42, 0, 8, 0, 0, 0, 1, 0}
	tiff = append(tiff, 0x0e, 0x01, 2, 0)
	var fieldLength [4]byte
	binary.LittleEndian.PutUint32(fieldLength[:], uint32(len(marker)+1))
	tiff = append(tiff, fieldLength[:]...)
	var valueOffset [4]byte
	binary.LittleEndian.PutUint32(valueOffset[:], 26)
	tiff = append(tiff, valueOffset[:]...)
	tiff = append(tiff, 0, 0, 0, 0)
	tiff = append(tiff, marker...)
	tiff = append(tiff, 0)
	payload := append([]byte("Exif\x00\x00"), tiff...)
	segment := []byte{0xff, 0xe1, 0, 0}
	binary.BigEndian.PutUint16(segment[2:], uint16(len(payload)+2))
	segment = append(segment, payload...)
	result := make([]byte, 0, len(data)+len(segment))
	result = append(result, data[:2]...)
	result = append(result, segment...)
	result = append(result, data[2:]...)
	if err := os.WriteFile(path, result, 0600); err != nil {
		t.Fatal(err)
	}
}

func injectPNGMetadata(t *testing.T, path, marker string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) < 33 || string(data[:8]) != "\x89PNG\r\n\x1a\n" || string(data[12:16]) != "IHDR" {
		t.Fatalf("generated PNG has an invalid header")
	}
	ihdrLength := int(binary.BigEndian.Uint32(data[8:12]))
	offset := 8 + 12 + ihdrLength
	if offset > len(data) {
		t.Fatalf("generated PNG has an invalid IHDR chunk")
	}
	payload := append([]byte("Description\x00"), []byte(marker)...)
	chunkData := append([]byte("tEXt"), payload...)
	chunk := make([]byte, 4+len(chunkData)+4)
	binary.BigEndian.PutUint32(chunk[:4], uint32(len(payload)))
	copy(chunk[4:], chunkData)
	binary.BigEndian.PutUint32(chunk[4+len(chunkData):], crc32.ChecksumIEEE(chunkData))
	result := make([]byte, 0, len(data)+len(chunk))
	result = append(result, data[:offset]...)
	result = append(result, chunk...)
	result = append(result, data[offset:]...)
	if err := os.WriteFile(path, result, 0600); err != nil {
		t.Fatal(err)
	}
}

func runGeneratorFFmpeg(t *testing.T, ffmpegPath string, args ...string) {
	t.Helper()
	cmd := exec.Command(ffmpegPath, append([]string{"-nostdin", "-v", "error"}, args...)...)
	var stderr limitedDiagnosticBuffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("generate fixture with ffmpeg: %v: %s", err, stderr.String())
	}
}

func bytesToMiB(n uint64) float64 {
	return float64(n) / (1024 * 1024)
}

func formatMiB(n uint64) string {
	return fmt.Sprintf("%.2f MiB", bytesToMiB(n))
}
