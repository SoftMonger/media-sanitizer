package cleaner

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"

	"media-sanitizer/internal/ffmpeg"
)

func CleanFile(ctx context.Context, ffmpegPath, inputPath, outputPath string) error {
	ext := strings.ToLower(filepath.Ext(inputPath))
	switch ext {
	case ".jpg", ".jpeg":
		return cleanJPEG(inputPath, outputPath)
	case ".png":
		return cleanPNG(inputPath, outputPath)
	case ".webp":
		return cleanWebP(inputPath, outputPath)
	case ".bmp":
		return runFFmpeg(ctx, ffmpegPath, "-i", inputPath, "-map", "0:v:0", "-map_metadata", "-1", "-frames:v", "1", "-max_muxing_queue_size", "1024", "-y", outputPath)
	case ".tif", ".tiff":
		return runFFmpeg(ctx, ffmpegPath, "-i", inputPath, "-map", "0:v:0", "-map_metadata", "-1", "-frames:v", "1", "-max_muxing_queue_size", "1024", "-y", outputPath)
	case ".pdf":
		return cleanPDF(ctx, inputPath, outputPath)
	case ".mp4", ".mov", ".mkv", ".webm", ".avi", ".m4v", ".mp3", ".m4a", ".aac", ".wav", ".flac", ".ogg", ".opus":
		return runFFmpeg(ctx, ffmpegPath, "-i", inputPath, "-map", "0", "-map_metadata", "-1", "-map_metadata:s", "-1", "-map_chapters", "-1", "-max_muxing_queue_size", "1024", "-c", "copy", "-y", outputPath)
	default:
		return fmt.Errorf("unsupported file type: %s", ext)
	}
}

func cleanPDF(ctx context.Context, inputPath, outputPath string) error {
	input, err := os.Open(inputPath)
	if err != nil {
		return err
	}
	defer input.Close()

	conf := model.NewDefaultConfiguration()
	conf.Cmd = model.REMOVEPROPERTIES
	pdf, err := api.ReadValidateAndOptimize(ctx, input, conf, nil)
	if err != nil {
		return fmt.Errorf("read PDF: %w", err)
	}
	pdf.Info = nil
	pdf.DirectInfoDict = nil
	pdf.Title = ""
	pdf.Subject = ""
	pdf.Author = ""
	pdf.Creator = ""
	pdf.Producer = ""
	pdf.XRefTable.CreationDate = ""
	pdf.ModDate = ""
	pdf.Keywords = ""
	pdf.KeywordList = nil
	pdf.Properties = nil
	pdf.CatalogXMPMeta = nil
	delete(pdf.RootDict, "Metadata")
	delete(pdf.RootDict, "PieceInfo")
	if err := removePDFActiveContent(ctx, pdf); err != nil {
		return fmt.Errorf("remove PDF attachments and active content: %w", err)
	}
	if err := api.OptimizeContext(ctx, pdf); err != nil {
		return fmt.Errorf("remove unreferenced PDF metadata: %w", err)
	}
	if err := api.WriteContextFile(ctx, pdf, outputPath); err != nil {
		return fmt.Errorf("write cleaned PDF: %w", err)
	}
	return nil
}

func runFFmpeg(ctx context.Context, path string, args ...string) error {
	if err := ffmpeg.Run(ctx, path, args...); err != nil {
		return fmt.Errorf("ffmpeg failed: %w", err)
	}
	return nil
}

func cleanJPEG(inputPath, outputPath string) error {
	in, err := os.Open(inputPath)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(outputPath)
	if err != nil {
		return err
	}
	ok := false
	defer func() {
		_ = out.Close()
		if !ok {
			_ = os.Remove(outputPath)
		}
	}()
	if err := stripJPEGMetadata(in, out); err != nil {
		return err
	}
	if err := out.Sync(); err != nil {
		return err
	}
	ok = true
	return nil
}

func cleanPNG(inputPath, outputPath string) error {
	in, err := os.Open(inputPath)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(outputPath)
	if err != nil {
		return err
	}
	ok := false
	defer func() {
		_ = out.Close()
		if !ok {
			_ = os.Remove(outputPath)
		}
	}()
	if err := stripPNGMetadata(in, out); err != nil {
		return err
	}
	if err := out.Sync(); err != nil {
		return err
	}
	ok = true
	return nil
}

func cleanWebP(inputPath, outputPath string) error {
	in, err := os.Open(inputPath)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(outputPath)
	if err != nil {
		return err
	}
	ok := false
	defer func() {
		_ = out.Close()
		if !ok {
			_ = os.Remove(outputPath)
		}
	}()
	if err := stripWebPMetadata(in, out); err != nil {
		return err
	}
	if err := out.Sync(); err != nil {
		return err
	}
	ok = true
	return nil
}
