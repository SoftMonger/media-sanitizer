package ffmpeg

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"
)

func Run(ctx context.Context, path string, args ...string) error {
	cmdArgs := append([]string{"-nostdin", "-hide_banner", "-loglevel", "error"}, args...)
	cmd := CommandContext(ctx, path, cmdArgs...)
	cmd.Stdout = io.Discard
	var diagnostics limitedDiagnosticBuffer
	cmd.Stderr = &diagnostics
	if err := cmd.Run(); err != nil {
		if output := strings.TrimSpace(diagnostics.String()); output != "" {
			return fmt.Errorf("%w: %s", err, output)
		}
		return err
	}
	return nil
}

type limitedDiagnosticBuffer struct {
	bytes.Buffer
}

func (b *limitedDiagnosticBuffer) Write(p []byte) (int, error) {
	const maxDiagnosticBytes = 16 << 10
	remaining := maxDiagnosticBytes - b.Len()
	if remaining <= 0 {
		return len(p), nil
	}
	if len(p) > remaining {
		_, _ = b.Buffer.Write(p[:remaining])
		return len(p), nil
	}
	return b.Buffer.Write(p)
}
