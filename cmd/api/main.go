package main

import (
	"errors"
	"flag"
	"fmt"
	"os"

	"media-sanitizer/internal/cli"
)

func main() {
	if err := cli.Run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		if !errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(os.Stderr, "media-sanitizer-api:", err)
		}
		os.Exit(1)
	}
}
