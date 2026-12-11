//go:build linux

package ffmpeg

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
)

//go:embed ffmpeg
var binary []byte

func Prepare() (string, func(), error) {
	dir, err := os.MkdirTemp("", "media-sanitizer-ffmpeg-*")
	if err != nil {
		return "", nil, err
	}
	path := filepath.Join(dir, "ffmpeg")
	if err := os.WriteFile(path, binary, 0755); err != nil {
		_ = os.RemoveAll(dir)
		return "", nil, fmt.Errorf("extract ffmpeg: %w", err)
	}
	if err := os.Chmod(path, 0755); err != nil {
		_ = os.RemoveAll(dir)
		return "", nil, fmt.Errorf("make ffmpeg executable: %w", err)
	}
	return path, func() { _ = os.RemoveAll(dir) }, nil
}
