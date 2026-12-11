package cli

import (
	"bytes"
	"strings"
	"testing"
)

func TestRunValidatesArgumentsBeforePreparingFFmpeg(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{name: "operation is required", args: []string{"-input", "sample.jpg"}, want: "-operation is required"},
		{name: "input is required", args: []string{"-operation", "clean"}, want: "-input is required"},
		{name: "conversion target is required", args: []string{"-operation", "convert", "-input", "sample.jpg"}, want: "-target is required"},
		{name: "unknown operation", args: []string{"-operation", "unknown", "-input", "sample.jpg"}, want: `unsupported operation "unknown"`},
		{name: "positional arguments rejected", args: []string{"-operation", "clean", "-input", "sample.jpg", "extra"}, want: "unexpected positional arguments"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			err := Run(tt.args, &stdout, &stderr)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Run() error = %v, want text %q", err, tt.want)
			}
		})
	}
}

func TestRunHelp(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if err := Run([]string{"-h"}, &stdout, &stderr); err != nil {
		t.Fatalf("Run(-h) error = %v", err)
	}
	if !strings.Contains(stderr.String(), "Usage: media-sanitizer-api") ||
		!strings.Contains(stderr.String(), "-operation") ||
		!strings.Contains(stderr.String(), "-input") {
		t.Fatalf("help text is incomplete: %s", stderr.String())
	}
}
