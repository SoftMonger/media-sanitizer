package media

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"

	"media-sanitizer/internal/cleaner"
	"media-sanitizer/internal/ffmpeg"
)

type Operation string

const (
	OperationClean            Operation = "clean"
	OperationConvert          Operation = "convert"
	OperationPDFOptimize      Operation = "pdf-optimize"
	OperationPDFSplit         Operation = "pdf-split"
	OperationPDFExtractImages Operation = "pdf-extract-images"
)

type Result struct {
	Path     string
	Filename string
}

func Process(ctx context.Context, ffmpegPath, inputPath, originalName, outputDir string, operation Operation, target string, compress bool) (Result, error) {
	inputExt := strings.ToLower(filepath.Ext(originalName))
	base := strings.TrimSuffix(filepath.Base(originalName), filepath.Ext(originalName))
	if base == "" || base == "." {
		return Result{}, fmt.Errorf("invalid filename")
	}

	switch operation {
	case OperationClean:
		filename := base + "_clean" + inputExt
		outputPath := filepath.Join(outputDir, filename)
		if err := cleaner.CleanFile(ctx, ffmpegPath, inputPath, outputPath); err != nil {
			return Result{}, err
		}
		return Result{Path: outputPath, Filename: filename}, nil
	case OperationConvert:
		return convert(ctx, ffmpegPath, inputPath, inputExt, base, outputDir, target, compress)
	case OperationPDFOptimize:
		if inputExt != ".pdf" {
			return Result{}, fmt.Errorf("PDF optimization requires a PDF file")
		}
		filename := base + "_converted.pdf"
		outputPath := filepath.Join(outputDir, filename)
		conf := model.NewDefaultConfiguration()
		if err := api.OptimizeFile(ctx, inputPath, outputPath, conf, nil); err != nil {
			return Result{}, fmt.Errorf("optimize PDF: %w", err)
		}
		return Result{Path: outputPath, Filename: filename}, nil
	case OperationPDFSplit:
		return processPDFArchive(ctx, inputPath, base, outputDir, "pages")
	case OperationPDFExtractImages:
		return processPDFArchive(ctx, inputPath, base, outputDir, "images")
	default:
		return Result{}, fmt.Errorf("unknown processing operation: %q", operation)
	}
}

func convert(ctx context.Context, ffmpegPath, inputPath, inputExt, base, outputDir, target string, compress bool) (Result, error) {
	target = strings.ToLower(strings.TrimPrefix(target, "."))
	outputExt, err := conversionOutputExt(inputExt, target)
	if err != nil {
		return Result{}, err
	}
	if compress && (!isImage(inputExt) || target == "pdf") {
		return Result{}, fmt.Errorf("image compression is only available for raster image outputs")
	}

	filename := convertedFilename(base, inputExt, outputExt)
	outputPath := filepath.Join(outputDir, filename)

	if isImage(inputExt) {
		if target == "pdf" {
			pngPath := filepath.Join(outputDir, "pdf-image.png")
			if err := runFFmpeg(ctx, ffmpegPath, "-i", inputPath, "-map", "0:v:0", "-map_metadata", "-1", "-frames:v", "1", "-max_muxing_queue_size", "1024", "-y", pngPath); err != nil {
				return Result{}, fmt.Errorf("prepare image for PDF: %w", err)
			}
			conf := model.NewDefaultConfiguration()
			if err := api.ImportImagesFile(ctx, []string{pngPath}, outputPath, api.DefaultImportConfig(), conf); err != nil {
				return Result{}, fmt.Errorf("convert image to PDF: %w", err)
			}
			return Result{Path: outputPath, Filename: filename}, nil
		}
		args := imageConversionArgs(inputPath, outputPath, target, compress)
		if err := runFFmpeg(ctx, ffmpegPath, args...); err != nil {
			return Result{}, err
		}
		return Result{Path: outputPath, Filename: filename}, nil
	}

	args, err := mediaConversionArgs(inputPath, outputPath, target, isVideo(inputExt))
	if err != nil {
		return Result{}, err
	}
	if err := runFFmpeg(ctx, ffmpegPath, args...); err != nil {
		return Result{}, err
	}
	return Result{Path: outputPath, Filename: filename}, nil
}

func conversionOutputExt(inputExt, target string) (string, error) {
	switch {
	case isImage(inputExt):
		switch target {
		case "jpg":
			return ".jpg", nil
		case "png":
			return ".png", nil
		case "webp":
			return ".webp", nil
		case "pdf":
			return ".pdf", nil
		}
	case isVideo(inputExt):
		switch target {
		case "mp4":
			return ".mp4", nil
		case "webm":
			return ".webm", nil
		case "gif":
			return ".gif", nil
		case "mp3":
			return ".mp3", nil
		case "wav":
			return ".wav", nil
		}
	case isAudio(inputExt):
		switch target {
		case "mp3":
			return ".mp3", nil
		case "wav":
			return ".wav", nil
		case "ogg":
			return ".ogg", nil
		case "flac":
			return ".flac", nil
		}
	}
	return "", fmt.Errorf("unsupported conversion from %s to %s", inputExt, target)
}

func convertedFilename(base, inputExt, outputExt string) string {
	if strings.EqualFold(inputExt, outputExt) {
		return base + "_converted" + outputExt
	}
	return base + outputExt
}

func imageConversionArgs(inputPath, outputPath, target string, compress bool) []string {
	args := []string{"-i", inputPath, "-map", "0:v:0", "-map_metadata", "-1", "-frames:v", "1", "-max_muxing_queue_size", "1024"}
	switch target {
	case "jpg":
		quality := "2"
		if compress {
			quality = "3"
		}
		args = append(args, "-q:v", quality)
	case "png":
		level := "6"
		if compress {
			level = "9"
		}
		args = append(args, "-compression_level", level)
	case "webp":
		quality := "95"
		if compress {
			quality = "88"
		}
		args = append(args, "-c:v", "libwebp", "-quality", quality)
	}
	return append(args, "-y", outputPath)
}

func mediaConversionArgs(inputPath, outputPath, target string, video bool) ([]string, error) {
	args := []string{"-i", inputPath, "-map_metadata", "-1", "-map_metadata:s", "-1", "-map_chapters", "-1", "-max_muxing_queue_size", "1024"}
	if video {
		switch target {
		case "mp4":
			args = append(args, "-c:v", "libx264", "-preset", "medium", "-crf", "23", "-c:a", "aac", "-b:a", "192k", "-movflags", "+faststart")
		case "webm":
			args = append(args, "-c:v", "libvpx-vp9", "-crf", "32", "-b:v", "0", "-c:a", "libopus", "-b:a", "128k")
		case "gif":
			args = append(args, "-filter_complex_threads", "2", "-filter_complex", "[0:v]fps=15,scale=480:-1:flags=lanczos,split[s0][s1];[s0]palettegen=max_colors=128:stats_mode=single[p];[s1][p]paletteuse=dither=bayer:bayer_scale=3", "-threads", "2", "-an")
		case "mp3":
			args = append(args, "-vn", "-c:a", "libmp3lame", "-b:a", "320k")
		case "wav":
			args = append(args, "-vn", "-c:a", "pcm_s16le")
		default:
			return nil, fmt.Errorf("unsupported video output: %s", target)
		}
	} else {
		switch target {
		case "mp3":
			args = append(args, "-vn", "-c:a", "libmp3lame", "-b:a", "320k")
		case "wav":
			args = append(args, "-vn", "-c:a", "pcm_s16le")
		case "ogg":
			args = append(args, "-vn", "-c:a", "libvorbis", "-q:a", "5")
		case "flac":
			args = append(args, "-vn", "-c:a", "flac", "-compression_level", "8")
		default:
			return nil, fmt.Errorf("unsupported audio output: %s", target)
		}
	}
	return append(args, "-y", outputPath), nil
}

func processPDFArchive(ctx context.Context, inputPath, base, outputDir, action string) (Result, error) {
	if strings.ToLower(filepath.Ext(inputPath)) != ".pdf" {
		return Result{}, fmt.Errorf("PDF operation requires a PDF file")
	}
	workDir := filepath.Join(outputDir, "pdf-"+action)
	if err := os.Mkdir(workDir, 0700); err != nil {
		return Result{}, fmt.Errorf("create PDF work directory: %w", err)
	}
	conf := model.NewDefaultConfiguration()
	switch action {
	case "pages":
		if err := api.SplitFile(ctx, inputPath, workDir, 1, conf); err != nil {
			return Result{}, fmt.Errorf("split PDF: %w", err)
		}
	case "images":
		if err := api.ExtractImagesFile(ctx, inputPath, workDir, nil, conf); err != nil {
			return Result{}, fmt.Errorf("extract PDF images: %w", err)
		}
	default:
		return Result{}, fmt.Errorf("unsupported PDF archive operation: %s", action)
	}
	filename := base + "_" + action + ".zip"
	outputPath := filepath.Join(outputDir, filename)
	if err := zipDirectory(outputPath, workDir); err != nil {
		return Result{}, err
	}
	return Result{Path: outputPath, Filename: filename}, nil
}

func zipDirectory(outputPath, sourceDir string) (err error) {
	out, err := os.OpenFile(outputPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return fmt.Errorf("create ZIP output: %w", err)
	}
	zw := zip.NewWriter(out)
	entryCount := 0
	walkErr := filepath.WalkDir(sourceDir, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == sourceDir || entry.IsDir() {
			return nil
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("unexpected non-file in PDF output: %s", path)
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(sourceDir, path)
		if err != nil {
			return err
		}
		header, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		header.Name = filepath.ToSlash(rel)
		header.Method = zip.Deflate
		writer, err := zw.CreateHeader(header)
		if err != nil {
			return err
		}
		file, err := os.Open(path)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(writer, file)
		closeErr := file.Close()
		if copyErr != nil || closeErr != nil {
			return errors.Join(copyErr, closeErr)
		}
		entryCount++
		return nil
	})
	zipErr := zw.Close()
	closeErr := out.Close()
	if err := errors.Join(walkErr, zipErr, closeErr); err != nil {
		_ = os.Remove(outputPath)
		return fmt.Errorf("create PDF ZIP: %w", err)
	}
	if entryCount == 0 {
		_ = os.Remove(outputPath)
		return fmt.Errorf("PDF operation produced no files")
	}
	return nil
}

func runFFmpeg(ctx context.Context, path string, args ...string) error {
	if err := ffmpeg.Run(ctx, path, args...); err != nil {
		return fmt.Errorf("ffmpeg failed: %w", err)
	}
	return nil
}

func isImage(ext string) bool {
	switch ext {
	case ".jpg", ".jpeg", ".png", ".webp", ".bmp", ".tif", ".tiff":
		return true
	default:
		return false
	}
}

func isVideo(ext string) bool {
	switch ext {
	case ".mp4", ".mkv", ".mov", ".avi", ".webm", ".m4v":
		return true
	default:
		return false
	}
}

func isAudio(ext string) bool {
	switch ext {
	case ".mp3", ".wav", ".ogg", ".flac", ".m4a", ".aac", ".opus":
		return true
	default:
		return false
	}
}
