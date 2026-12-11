package ffmpeg

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunIncludesFFmpegDiagnostics(t *testing.T) {
	path, cleanup, err := Prepare()
	if err != nil {
		t.Fatalf("prepare embedded ffmpeg: %v", err)
	}
	defer cleanup()

	missingInput := filepath.Join(t.TempDir(), "missing input.mp4")
	err = Run(context.Background(), path, "-i", missingInput, "-f", "null", "-")
	if err == nil {
		t.Fatal("expected FFmpeg to reject a missing input")
	}
	if !strings.Contains(err.Error(), "Error opening input") && !strings.Contains(err.Error(), "No such file or directory") {
		t.Fatalf("FFmpeg diagnostic was not included: %v", err)
	}
}
