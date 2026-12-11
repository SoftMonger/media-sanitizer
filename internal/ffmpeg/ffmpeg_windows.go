//go:build windows

package ffmpeg

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
)

//go:embed ffmpeg.exe
var binary []byte

func Prepare() (string, func(), error) {
	dir, err := os.MkdirTemp("", "media-sanitizer-ffmpeg-*")
	if err != nil {
		return "", nil, err
	}
	path := filepath.Join(dir, "ffmpeg.exe")
	if err := os.WriteFile(path, binary, 0700); err != nil {
		_ = os.RemoveAll(dir)
		return "", nil, fmt.Errorf("extract ffmpeg: %w", err)
	}
	return path, func() { _ = os.RemoveAll(dir) }, nil
}
