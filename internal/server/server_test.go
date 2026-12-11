package server

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestHeartbeatTimeoutWaitsForAllActiveTasks(t *testing.T) {
	app := &App{
		closed:   make(chan struct{}),
		lastPing: time.Now().Add(-heartbeatTimeout - time.Second),
	}
	if !app.beginTask() || !app.beginTask() {
		t.Fatal("could not register active tasks")
	}
	now := time.Now()
	if app.expireIfIdle(now) {
		t.Fatal("heartbeat timeout expired while tasks were active")
	}
	app.endTask()
	if app.expireIfIdle(now) {
		t.Fatal("heartbeat timeout expired while one task was still active")
	}
	app.endTask()
	if !app.expireIfIdle(now) {
		t.Fatal("heartbeat timeout did not expire after all tasks completed")
	}
	select {
	case <-app.Closed():
	default:
		t.Fatal("server closed channel was not signaled")
	}
	if app.beginTask() {
		t.Fatal("task started after server shutdown")
	}
}

func TestProcessStreamsMultipartFileAndFields(t *testing.T) {
	tempDir := t.TempDir()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	file, err := writer.CreateFormFile("file", "sample.mp4")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(file, "video"); err != nil {
		t.Fatal(err)
	}
	for key, value := range map[string]string{
		"operation": "not-an-operation",
		"target":    "mp4",
		"compress":  "false",
	} {
		if err := writer.WriteField(key, value); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:1234/api/process", &body)
	request.Host = "127.0.0.1:1234"
	request.Header.Set("Origin", "http://127.0.0.1:1234")
	request.Header.Set("Content-Type", writer.FormDataContentType())
	response := httptest.NewRecorder()

	(&App{tempDir: tempDir}).ServeHTTP(response, request)

	if response.Code != http.StatusUnprocessableEntity || !strings.Contains(response.Body.String(), "unknown processing operation") {
		t.Fatalf("unexpected response: %d %q", response.Code, response.Body.String())
	}
	entries, err := os.ReadDir(tempDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("temporary upload was not removed: %v", entries)
	}
}

func TestProcessRejectsOversizedFormField(t *testing.T) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.WriteField("target", strings.Repeat("x", maxFormFieldBytes+1)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:1234/api/process", &body)
	request.Host = "127.0.0.1:1234"
	request.Header.Set("Origin", "http://127.0.0.1:1234")
	request.Header.Set("Content-Type", writer.FormDataContentType())
	response := httptest.NewRecorder()

	(&App{tempDir: t.TempDir()}).ServeHTTP(response, request)

	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "form field is too large") {
		t.Fatalf("unexpected response: %d %q", response.Code, response.Body.String())
	}
}
