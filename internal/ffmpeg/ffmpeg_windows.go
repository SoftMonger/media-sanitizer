//go:build windows

package ffmpeg

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
)

//go:embed ffmpeg.exe*
var embeddedFiles embed.FS

func Prepare() (string, func(), error) {
	binary, err := embeddedFiles.ReadFile("ffmpeg.exe")
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", nil, fmt.Errorf("read embedded ffmpeg: %w", err)
	}
	return prepare(binary, "ffmpeg.exe", 0700, false)
}
