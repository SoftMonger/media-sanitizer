package ffmpeg

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
)

func prepare(binary []byte, executableName string, mode fs.FileMode, ensureExecutable bool) (string, func(), error) {
	if len(binary) == 0 {
		executablePath, _ := os.Executable()
		path, err := findFFmpeg(executableName, executablePath)
		if err != nil {
			return "", nil, fmt.Errorf(
				"FFmpeg is not embedded; provide %s beside the application or make it available in PATH: %w",
				executableName,
				err,
			)
		}
		return path, func() {}, nil
	}

	dir, err := os.MkdirTemp("", "media-sanitizer-ffmpeg-*")
	if err != nil {
		return "", nil, err
	}
	path := filepath.Join(dir, executableName)
	if err := os.WriteFile(path, binary, mode); err != nil {
		_ = os.RemoveAll(dir)
		return "", nil, fmt.Errorf("extract ffmpeg: %w", err)
	}
	if ensureExecutable {
		if err := os.Chmod(path, mode); err != nil {
			_ = os.RemoveAll(dir)
			return "", nil, fmt.Errorf("make ffmpeg executable: %w", err)
		}
	}
	return path, func() { _ = os.RemoveAll(dir) }, nil
}

func findFFmpeg(executableName, applicationPath string) (string, error) {
	if applicationPath != "" {
		candidate := filepath.Join(filepath.Dir(applicationPath), executableName)
		info, err := os.Stat(candidate)
		if err == nil && info.Mode().IsRegular() && (runtime.GOOS == "windows" || info.Mode().Perm()&0111 != 0) {
			return candidate, nil
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("check adjacent FFmpeg: %w", err)
		}
	}
	var pathErrors error
	for _, directory := range filepath.SplitList(os.Getenv("PATH")) {
		if directory == "" || !filepath.IsAbs(directory) {
			continue
		}
		candidate := filepath.Join(directory, executableName)
		info, err := os.Stat(candidate)
		if err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				pathErrors = errors.Join(pathErrors, fmt.Errorf("check %s: %w", candidate, err))
			}
			continue
		}
		if info.Mode().IsRegular() && (runtime.GOOS == "windows" || info.Mode().Perm()&0111 != 0) {
			return candidate, nil
		}
	}
	if pathErrors != nil {
		return "", errors.Join(fmt.Errorf("%s not found in PATH", executableName), pathErrors)
	}
	return "", fmt.Errorf("%s not found in PATH", executableName)
}
