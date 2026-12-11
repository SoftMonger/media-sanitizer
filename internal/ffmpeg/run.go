package ffmpeg

import (
	"context"
	"io"
)

func Run(ctx context.Context, path string, args ...string) error {
	cmd := CommandContext(ctx, path, args...)
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	return cmd.Run()
}
