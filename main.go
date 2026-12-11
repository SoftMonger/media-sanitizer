package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"media-sanitizer/internal/ffmpeg"
	"media-sanitizer/internal/server"
	"media-sanitizer/internal/webui"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	ffmpegPath, cleanupFFmpeg, err := ffmpeg.Prepare()
	if err != nil {
		return fmt.Errorf("prepare embedded ffmpeg: %w", err)
	}
	defer cleanupFFmpeg()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	defer listener.Close()

	tempDir, err := os.MkdirTemp("", "media-sanitizer-*")
	if err != nil {
		return fmt.Errorf("create temporary directory: %w", err)
	}
	defer os.RemoveAll(tempDir)

	handler := server.New(ffmpegPath, tempDir, webui.Files)
	httpServer := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	serverErr := make(chan error, 1)
	go func() {
		serverErr <- httpServer.Serve(listener)
	}()

	url := "http://" + listener.Addr().String()
	log.Printf("Media Sanitizer listening at %s", url)
	if err := openBrowser(url); err != nil {
		log.Printf("Could not launch a browser automatically: %v", err)
		log.Printf("Open this address manually: %s", url)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	select {
	case err := <-serverErr:
		if !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("HTTP server: %w", err)
		}
	case <-handler.Closed():
		log.Print("Browser heartbeat expired; shutting down")
	case <-ctx.Done():
		log.Print("Shutdown requested")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown HTTP server: %w", err)
	}
	return nil
}

func openBrowser(url string) error {
	candidates := browserCandidates()
	for _, name := range candidates {
		path, err := findExecutable(name)
		if err != nil {
			continue
		}
		cmd := command(path, "--app="+url)
		if err := cmd.Start(); err == nil {
			go func() { _ = cmd.Wait() }()
			return nil
		}
	}

	var fallback string
	switch runtime.GOOS {
	case "windows":
		fallback = "rundll32"
		cmd := command(fallback, "url.dll,FileProtocolHandler", url)
		if err := cmd.Start(); err != nil {
			return fmt.Errorf("open default browser: %w", err)
		}
		go func() { _ = cmd.Wait() }()
		return nil
	case "linux":
		fallback = "xdg-open"
	}
	if fallback == "" {
		return fmt.Errorf("no supported browser launcher for %s", runtime.GOOS)
	}
	path, err := findExecutable(fallback)
	if err != nil {
		return err
	}
	cmd := command(path, url)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("open default browser: %w", err)
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

func browserCandidates() []string {
	if runtime.GOOS == "windows" {
		candidates := []string{"chrome.exe", "msedge.exe", "brave.exe"}
		programFiles := []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("LocalAppData")}
		for _, root := range programFiles {
			if root == "" {
				continue
			}
			candidates = append(candidates,
				filepath.Join(root, "Google", "Chrome", "Application", "chrome.exe"),
				filepath.Join(root, "Microsoft", "Edge", "Application", "msedge.exe"),
				filepath.Join(root, "BraveSoftware", "Brave-Browser", "Application", "brave.exe"),
			)
		}
		return candidates
	}
	return []string{"google-chrome", "google-chrome-stable", "microsoft-edge", "chromium", "chromium-browser", "brave-browser"}
}

func findExecutable(name string) (string, error) {
	if filepath.IsAbs(name) {
		if _, err := os.Stat(name); err == nil {
			return name, nil
		}
		return "", fmt.Errorf("executable not found: %s", name)
	}
	return exec.LookPath(name)
}
