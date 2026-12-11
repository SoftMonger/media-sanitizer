package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"media-sanitizer/internal/ffmpeg"
	"media-sanitizer/internal/media"
)

type result struct {
	Path     string `json:"path"`
	Filename string `json:"filename"`
}

func Run(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("media-sanitizer-api", flag.ContinueOnError)
	flags.SetOutput(stderr)

	operation := flags.String("operation", "", "Operation: clean, convert, pdf-optimize, pdf-split, pdf-extract-images")
	input := flags.String("input", "", "Path to the input file")
	outputDir := flags.String("output-dir", "", "Output directory (defaults to the input file's directory)")
	target := flags.String("target", "", "Conversion target format: jpg, png, webp, pdf, mp4, webm, gif, mp3, wav, ogg, flac")
	compress := flags.Bool("compress", false, "Enable image compression")
	flags.Usage = func() {
		fmt.Fprintln(stderr, "Usage: media-sanitizer-api -operation <operation> -input <file> [options]")
		flags.PrintDefaults()
		fmt.Fprintln(stderr, "\nExample: media-sanitizer-api -operation convert -input photo.jpg -target webp -output-dir converted")
	}

	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected positional arguments: %v", flags.Args())
	}
	if *operation == "" {
		return fmt.Errorf("-operation is required")
	}
	switch media.Operation(*operation) {
	case media.OperationClean, media.OperationConvert, media.OperationPDFOptimize, media.OperationPDFSplit, media.OperationPDFExtractImages:
	default:
		return fmt.Errorf("unsupported operation %q", *operation)
	}
	if *input == "" {
		return fmt.Errorf("-input is required")
	}
	if *operation == string(media.OperationConvert) && *target == "" {
		return fmt.Errorf("-target is required for convert")
	}

	inputPath, err := filepath.Abs(*input)
	if err != nil {
		return fmt.Errorf("resolve input path: %w", err)
	}
	info, err := os.Stat(inputPath)
	if err != nil {
		return fmt.Errorf("open input: %w", err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("input is not a regular file: %s", inputPath)
	}

	destination := *outputDir
	if destination == "" {
		destination = filepath.Dir(inputPath)
	}
	destination, err = filepath.Abs(destination)
	if err != nil {
		return fmt.Errorf("resolve output directory: %w", err)
	}
	if err := os.MkdirAll(destination, 0700); err != nil {
		return fmt.Errorf("create output directory: %w", err)
	}

	ffmpegPath, cleanupFFmpeg, err := ffmpeg.Prepare()
	if err != nil {
		return fmt.Errorf("prepare embedded ffmpeg: %w", err)
	}
	defer cleanupFFmpeg()

	processed, err := media.Process(context.Background(), ffmpegPath, inputPath, filepath.Base(inputPath),
		destination, media.Operation(*operation), *target, *compress)
	if err != nil {
		return fmt.Errorf("process input: %w", err)
	}
	if err := json.NewEncoder(stdout).Encode(result{Path: processed.Path, Filename: processed.Filename}); err != nil {
		return fmt.Errorf("write result: %w", err)
	}
	return nil
}
