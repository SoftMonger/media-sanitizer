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
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"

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

func TestIntegrationTIFFMetadataCleaning(t *testing.T) {
	root := t.TempDir()
	ffmpegPath, cleanupFFmpeg, err := ffmpeg.Prepare()
	if err != nil {
		t.Fatalf("prepare embedded ffmpeg: %v", err)
	}
	defer cleanupFFmpeg()

	input := filepath.Join(root, "sample.tiff")
	runGeneratorFFmpeg(t, ffmpegPath,
		"-f", "lavfi", "-i", "color=c=red:s=16x16:d=1",
		"-frames:v", "1", "-y", input)
	injectTIFFExifGPS(t, input)
	if !tiffHasTag(t, input, 0x8769) || !tiffHasTag(t, input, 0x8825) {
		t.Fatal("generated TIFF is missing EXIF or GPS IFD pointers")
	}
	if !tiffHasChildTag(t, input, 0x8769, 0x9003) ||
		!tiffHasChildTag(t, input, 0x8769, 0x9286) ||
		!tiffHasChildTag(t, input, 0x8825, 2) {
		t.Fatal("generated TIFF is missing EXIF date/comment or GPS latitude tags")
	}
	source, err := os.ReadFile(input)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(source, []byte("MEDIA_SANITIZER_TIFF_PRIVATE")) {
		t.Fatal("generated TIFF is missing the EXIF UserComment")
	}

	result, err := Process(context.Background(), ffmpegPath, input, filepath.Base(input), root, OperationClean, "", false)
	if err != nil {
		t.Fatalf("clean TIFF metadata: %v", err)
	}
	if err := validateWithFFmpeg(ffmpegPath, result.Path); err != nil {
		t.Fatalf("validate cleaned TIFF: %v", err)
	}
	cleaned, err := os.ReadFile(result.Path)
	if err != nil {
		t.Fatal(err)
	}
	if tiffHasTag(t, result.Path, 0x8769) || tiffHasTag(t, result.Path, 0x8825) {
		t.Fatal("EXIF or GPS IFD pointer remains in cleaned TIFF")
	}
	if bytes.Contains(cleaned, []byte("MEDIA_SANITIZER_TIFF_PRIVATE")) {
		t.Fatal("EXIF UserComment remains in cleaned TIFF")
	}
}

func TestIntegrationPDFDeepCleaningRemovesAttachmentsAndJavaScript(t *testing.T) {
	root := t.TempDir()
	ffmpegPath, cleanupFFmpeg, err := ffmpeg.Prepare()
	if err != nil {
		t.Fatalf("prepare embedded ffmpeg: %v", err)
	}
	defer cleanupFFmpeg()

	imagePath := filepath.Join(root, "sample.png")
	runGeneratorFFmpeg(t, ffmpegPath,
		"-f", "lavfi", "-i", "color=c=red:s=16x16:d=1",
		"-frames:v", "1", "-y", imagePath)
	basePDF := filepath.Join(root, "base.pdf")
	if err := api.ImportImagesFile(context.Background(), []string{imagePath}, basePDF, api.DefaultImportConfig(), model.NewDefaultConfiguration()); err != nil {
		t.Fatalf("generate test PDF: %v", err)
	}

	attachmentPath := filepath.Join(root, "private-attachment.txt")
	if err := os.WriteFile(attachmentPath, []byte("MEDIA_SANITIZER_PDF_ATTACHMENT_PRIVATE"), 0600); err != nil {
		t.Fatalf("write PDF attachment: %v", err)
	}
	inputPDF := filepath.Join(root, "input.pdf")
	if err := api.AddAttachmentsFile(context.Background(), basePDF, inputPDF, []string{attachmentPath}, false, model.NewDefaultConfiguration()); err != nil {
		t.Fatalf("add PDF attachment: %v", err)
	}
	injectPDFJavaScript(t, inputPDF)

	const scriptMarker = "MEDIA_SANITIZER_PDF_JAVASCRIPT_PRIVATE"
	input, err := os.Open(inputPDF)
	if err != nil {
		t.Fatalf("open input PDF: %v", err)
	}
	sourcePDF, err := api.ReadValidateAndOptimize(context.Background(), input, model.NewDefaultConfiguration(), nil)
	closeErr := input.Close()
	if err != nil {
		t.Fatalf("read input PDF: %v", err)
	}
	if closeErr != nil {
		t.Fatalf("close input PDF: %v", closeErr)
	}
	attachments, err := sourcePDF.ListAttachments(context.Background())
	if err != nil {
		t.Fatalf("list input PDF attachments: %v", err)
	}
	if len(attachments) != 1 {
		t.Fatalf("input PDF has %d attachments, want 1", len(attachments))
	}
	openAction, found := sourcePDF.RootDict.Find("OpenAction")
	if !found {
		t.Fatal("test PDF is missing its OpenAction")
	}
	action, err := sourcePDF.XRefTable.DereferenceDict(openAction)
	if err != nil {
		t.Fatalf("read input PDF JavaScript action: %v", err)
	}
	scriptObject, found := action.Find("JS")
	if !found {
		t.Fatal("test PDF OpenAction is missing its JavaScript")
	}
	script, err := sourcePDF.XRefTable.Dereference(scriptObject)
	if err != nil {
		t.Fatalf("read input PDF JavaScript payload: %v", err)
	}
	if value, ok := script.(types.StringLiteral); !ok || !strings.Contains(string(value), scriptMarker) {
		t.Fatal("test PDF is missing its JavaScript payload")
	}

	result, err := Process(context.Background(), ffmpegPath, inputPDF, filepath.Base(inputPDF), root, OperationClean, "", false)
	if err != nil {
		t.Fatalf("clean PDF: %v", err)
	}
	if err := api.ValidateFile(context.Background(), result.Path, model.NewDefaultConfiguration(), nil); err != nil {
		t.Fatalf("validate cleaned PDF: %v", err)
	}
	cleanedFile, err := os.Open(result.Path)
	if err != nil {
		t.Fatalf("open cleaned PDF: %v", err)
	}
	cleanedPDF, err := api.ReadValidateAndOptimize(context.Background(), cleanedFile, model.NewDefaultConfiguration(), nil)
	closeErr = cleanedFile.Close()
	if err != nil {
		t.Fatalf("read cleaned PDF: %v", err)
	}
	if closeErr != nil {
		t.Fatalf("close cleaned PDF: %v", closeErr)
	}
	containsScript, err := pdfTreeContainsString(cleanedPDF, cleanedPDF.RootDict, scriptMarker, make(map[types.IndirectRef]struct{}))
	if err != nil {
		t.Fatalf("inspect cleaned PDF objects: %v", err)
	}
	if containsScript {
		t.Fatal("JavaScript payload remains in cleaned PDF")
	}
	attachments, err = cleanedPDF.ListAttachments(context.Background())
	if err != nil {
		t.Fatalf("list cleaned PDF attachments: %v", err)
	}
	if len(attachments) != 0 {
		t.Fatalf("cleaned PDF still has %d attachments", len(attachments))
	}
	for _, key := range []string{"OpenAction", "AA"} {
		if _, found := cleanedPDF.RootDict.Find(key); found {
			t.Errorf("catalog /%s remains in cleaned PDF", key)
		}
	}
	for _, tree := range []string{"EmbeddedFiles", "JavaScript"} {
		if err := cleanedPDF.LocateNameTree(tree, false); err != nil {
			t.Fatalf("locate cleaned PDF %s name tree: %v", tree, err)
		}
		if cleanedPDF.Names[tree] != nil {
			namesObject, found := cleanedPDF.RootDict.Find("Names")
			namesDict := types.Dict(nil)
			if found {
				namesDict, _ = cleanedPDF.XRefTable.DereferenceDict(namesObject)
			}
			t.Errorf("cleaned PDF still has a %s name tree: catalog Names=%v", tree, namesDict)
		}
	}
	page, _, _, err := cleanedPDF.PageDict(context.Background(), 1, false)
	if err != nil {
		t.Fatalf("read cleaned PDF page: %v", err)
	}
	if _, found := page.Find("AA"); found {
		t.Error("page additional actions remain in cleaned PDF")
	}
	if annotationsObject, found := page.Find("Annots"); found {
		annotations, err := cleanedPDF.XRefTable.DereferenceArray(annotationsObject)
		if err != nil {
			t.Fatalf("read cleaned PDF annotations: %v", err)
		}
		for _, annotationObject := range annotations {
			annotation, err := cleanedPDF.XRefTable.DereferenceDict(annotationObject)
			if err != nil {
				t.Fatalf("read cleaned PDF annotation: %v", err)
			}
			if actionObject, found := annotation.Find("A"); found {
				action, err := cleanedPDF.XRefTable.DereferenceDict(actionObject)
				if err != nil {
					t.Fatalf("read cleaned PDF annotation action: %v", err)
				}
				for _, key := range []string{"S", "JS"} {
					if _, found := action.Find(key); found {
						t.Errorf("JavaScript action /%s remains in cleaned PDF", key)
					}
				}
			}
		}
	}
}

func pdfTreeContainsString(pdf *model.Context, object types.Object, marker string, visited map[types.IndirectRef]struct{}) (bool, error) {
	switch object := object.(type) {
	case types.IndirectRef:
		if _, seen := visited[object]; seen {
			return false, nil
		}
		visited[object] = struct{}{}
		dereferenced, err := pdf.XRefTable.Dereference(object)
		if err != nil {
			return false, err
		}
		return pdfTreeContainsString(pdf, dereferenced, marker, visited)
	case types.Dict:
		for _, value := range object {
			found, err := pdfTreeContainsString(pdf, value, marker, visited)
			if err != nil || found {
				return found, err
			}
		}
	case types.Array:
		for _, value := range object {
			found, err := pdfTreeContainsString(pdf, value, marker, visited)
			if err != nil || found {
				return found, err
			}
		}
	case types.StreamDict:
		return pdfTreeContainsString(pdf, object.Dict, marker, visited)
	case *types.StreamDict:
		if object != nil {
			return pdfTreeContainsString(pdf, object.Dict, marker, visited)
		}
	case types.ObjectStreamDict:
		return pdfTreeContainsString(pdf, object.Dict, marker, visited)
	case *types.ObjectStreamDict:
		if object != nil {
			return pdfTreeContainsString(pdf, object.Dict, marker, visited)
		}
	case types.StringLiteral:
		return strings.Contains(string(object), marker), nil
	case types.HexLiteral:
		return strings.Contains(string(object), marker), nil
	}
	return false, nil
}

func injectPDFJavaScript(t *testing.T, path string) {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatalf("open PDF for JavaScript injection: %v", err)
	}
	pdf, err := api.ReadValidateAndOptimize(context.Background(), file, model.NewDefaultConfiguration(), nil)
	closeErr := file.Close()
	if err != nil {
		t.Fatalf("read PDF for JavaScript injection: %v", err)
	}
	if closeErr != nil {
		t.Fatalf("close PDF for JavaScript injection: %v", closeErr)
	}

	actionRef, err := pdf.IndRefForNewObject(types.Dict{
		"S":  types.Name("JavaScript"),
		"JS": types.StringLiteral("MEDIA_SANITIZER_PDF_JAVASCRIPT_PRIVATE"),
	})
	if err != nil {
		t.Fatalf("create JavaScript action: %v", err)
	}
	nameTreeRef, err := pdf.IndRefForNewObject(types.Dict{
		"Names": types.Array{types.StringLiteral("private-script"), *actionRef},
	})
	if err != nil {
		t.Fatalf("create JavaScript name tree: %v", err)
	}
	names, err := pdf.XRefTable.NamesDict()
	if err != nil {
		t.Fatalf("create PDF names dictionary: %v", err)
	}
	names["JavaScript"] = *nameTreeRef
	pdf.RootDict["OpenAction"] = *actionRef
	pdf.RootDict["AA"] = types.Dict{"WC": *actionRef}

	page, _, _, err := pdf.PageDict(context.Background(), 1, false)
	if err != nil {
		t.Fatalf("read PDF page for JavaScript injection: %v", err)
	}
	annotationRef, err := pdf.IndRefForNewObject(types.Dict{
		"Type":    types.Name("Annot"),
		"Subtype": types.Name("Link"),
		"Rect":    types.Array{types.Integer(0), types.Integer(0), types.Integer(16), types.Integer(16)},
		"A":       *actionRef,
	})
	if err != nil {
		t.Fatalf("create JavaScript annotation: %v", err)
	}
	page["AA"] = types.Dict{"O": *actionRef}
	page["Annots"] = types.Array{*annotationRef}
	if err := api.WriteContextFile(context.Background(), pdf, path); err != nil {
		t.Fatalf("write PDF with JavaScript: %v", err)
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

func injectTIFFExifGPS(t *testing.T, path string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) < 8 || string(data[:2]) != "II" || binary.LittleEndian.Uint16(data[2:4]) != 42 {
		t.Fatal("generated TIFF does not have a supported little-endian header")
	}
	firstIFD := binary.LittleEndian.Uint32(data[4:8])
	if int(firstIFD)+2 > len(data) {
		t.Fatal("generated TIFF has an invalid first IFD")
	}
	entryCount := int(binary.LittleEndian.Uint16(data[firstIFD : firstIFD+2]))
	ifdEnd := int(firstIFD) + 2 + entryCount*12 + 4
	if ifdEnd > len(data) {
		t.Fatal("generated TIFF has an incomplete first IFD")
	}
	for i := 0; i < entryCount; i++ {
		tagOffset := int(firstIFD) + 2 + i*12
		tag := binary.LittleEndian.Uint16(data[tagOffset : tagOffset+2])
		if tag == 0x8769 || tag == 0x8825 {
			t.Fatal("generated TIFF already has EXIF or GPS metadata")
		}
	}

	exifComment := append([]byte("ASCII\x00\x00\x00"), []byte("MEDIA_SANITIZER_TIFF_PRIVATE")...)
	exifComment = append(exifComment, 0)
	dateTime := []byte("2026:07:08 09:10:11\x00")
	mainIFDOffset := uint32(len(data))
	mainIFDSize := 2 + (entryCount+2)*12 + 4
	exifIFDOffset := mainIFDOffset + uint32(mainIFDSize)
	exifIFDSize := 2 + 2*12 + 4
	gpsIFDOffset := exifIFDOffset + uint32(exifIFDSize)
	gpsIFDSize := 2 + 2*12 + 4
	dateTimeOffset := gpsIFDOffset + uint32(gpsIFDSize)
	commentOffset := dateTimeOffset + uint32(len(dateTime))
	coordinatesOffset := commentOffset + uint32(len(exifComment))

	output := append([]byte(nil), data...)
	binary.LittleEndian.PutUint32(output[4:8], mainIFDOffset)
	appendIFDHeader(&output, entryCount+2)
	output = append(output, data[int(firstIFD)+2:int(firstIFD)+2+entryCount*12]...)
	appendTIFFEntry(&output, 0x8769, 4, 1, exifIFDOffset)
	appendTIFFEntry(&output, 0x8825, 4, 1, gpsIFDOffset)
	output = append(output, data[ifdEnd-4:ifdEnd]...)

	appendIFDHeader(&output, 2)
	appendTIFFEntry(&output, 0x9003, 2, uint32(len(dateTime)), dateTimeOffset)
	appendTIFFEntry(&output, 0x9286, 7, uint32(len(exifComment)), commentOffset)
	output = append(output, []byte{0, 0, 0, 0}...)

	appendIFDHeader(&output, 2)
	appendTIFFEntry(&output, 1, 2, 2, uint32('N'))
	appendTIFFEntry(&output, 2, 5, 3, coordinatesOffset)
	output = append(output, []byte{0, 0, 0, 0}...)
	output = append(output, dateTime...)
	output = append(output, exifComment...)
	for _, rational := range [][2]uint32{{37, 1}, {49, 1}, {1234, 100}} {
		var value [8]byte
		binary.LittleEndian.PutUint32(value[:4], rational[0])
		binary.LittleEndian.PutUint32(value[4:], rational[1])
		output = append(output, value[:]...)
	}
	if err := os.WriteFile(path, output, 0600); err != nil {
		t.Fatal(err)
	}
}

func appendIFDHeader(dst *[]byte, entryCount int) {
	var count [2]byte
	binary.LittleEndian.PutUint16(count[:], uint16(entryCount))
	*dst = append(*dst, count[:]...)
}

func appendTIFFEntry(dst *[]byte, tag, fieldType uint16, count, value uint32) {
	var entry [12]byte
	binary.LittleEndian.PutUint16(entry[:2], tag)
	binary.LittleEndian.PutUint16(entry[2:4], fieldType)
	binary.LittleEndian.PutUint32(entry[4:8], count)
	binary.LittleEndian.PutUint32(entry[8:12], value)
	*dst = append(*dst, entry[:]...)
}

func tiffHasTag(t *testing.T, path string, wanted uint16) bool {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) < 8 || string(data[:2]) != "II" || binary.LittleEndian.Uint16(data[2:4]) != 42 {
		t.Fatalf("invalid TIFF header in %s", filepath.Base(path))
	}
	ifdOffset := binary.LittleEndian.Uint32(data[4:8])
	if int(ifdOffset)+2 > len(data) {
		t.Fatalf("invalid TIFF IFD offset in %s", filepath.Base(path))
	}
	count := int(binary.LittleEndian.Uint16(data[ifdOffset : ifdOffset+2]))
	if int(ifdOffset)+2+count*12 > len(data) {
		t.Fatalf("incomplete TIFF IFD in %s", filepath.Base(path))
	}
	for i := 0; i < count; i++ {
		offset := int(ifdOffset) + 2 + i*12
		if binary.LittleEndian.Uint16(data[offset:offset+2]) == wanted {
			return true
		}
	}
	return false
}

func tiffHasChildTag(t *testing.T, path string, pointerTag, wanted uint16) bool {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) < 8 || string(data[:2]) != "II" || binary.LittleEndian.Uint16(data[2:4]) != 42 {
		t.Fatalf("invalid TIFF header in %s", filepath.Base(path))
	}
	rootOffset := binary.LittleEndian.Uint32(data[4:8])
	if int(rootOffset)+2 > len(data) {
		t.Fatalf("invalid TIFF IFD offset in %s", filepath.Base(path))
	}
	rootCount := int(binary.LittleEndian.Uint16(data[rootOffset : rootOffset+2]))
	if int(rootOffset)+2+rootCount*12 > len(data) {
		t.Fatalf("incomplete TIFF IFD in %s", filepath.Base(path))
	}
	for i := 0; i < rootCount; i++ {
		entryOffset := int(rootOffset) + 2 + i*12
		if binary.LittleEndian.Uint16(data[entryOffset:entryOffset+2]) != pointerTag {
			continue
		}
		childOffset := binary.LittleEndian.Uint32(data[entryOffset+8 : entryOffset+12])
		if int(childOffset)+2 > len(data) {
			t.Fatalf("invalid child TIFF IFD offset in %s", filepath.Base(path))
		}
		childCount := int(binary.LittleEndian.Uint16(data[childOffset : childOffset+2]))
		if int(childOffset)+2+childCount*12 > len(data) {
			t.Fatalf("incomplete child TIFF IFD in %s", filepath.Base(path))
		}
		for childIndex := 0; childIndex < childCount; childIndex++ {
			offset := int(childOffset) + 2 + childIndex*12
			if binary.LittleEndian.Uint16(data[offset:offset+2]) == wanted {
				return true
			}
		}
		return false
	}
	return false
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
