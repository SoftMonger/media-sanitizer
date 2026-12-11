//go:build linux

package ffmpeg

import (
	"context"
	"os/exec"
)

func Command(path string, args ...string) *exec.Cmd {
	return exec.Command(path, args...)
}

func CommandContext(ctx context.Context, path string, args ...string) *exec.Cmd {
	return exec.CommandContext(ctx, path, args...)
}
