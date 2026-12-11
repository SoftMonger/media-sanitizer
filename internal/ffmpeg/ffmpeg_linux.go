//go:build linux

package ffmpeg

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
)

//go:embed ffmpeg-linux*
var embeddedFiles embed.FS

func Prepare() (string, func(), error) {
	binary, err := embeddedFiles.ReadFile("ffmpeg-linux")
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", nil, fmt.Errorf("read embedded ffmpeg: %w", err)
	}
	return prepare(binary, "ffmpeg", 0755, true)
}
