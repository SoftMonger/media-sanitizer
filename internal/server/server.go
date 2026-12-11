package server

import (
	"io"
	"io/fs"
	"log"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"media-sanitizer/internal/media"
)

const maxUploadBytes = 2 << 30
const maxFormFieldBytes = 64 << 10
const heartbeatTimeout = 30 * time.Second

type App struct {
	ffmpegPath   string
	tempDir      string
	files        fs.FS
	activityMu   sync.Mutex
	lastPing     time.Time
	activeTasks  int
	shuttingDown bool
	closed       chan struct{}
}

func New(ffmpegPath, tempDir string, files fs.FS) *App {
	app := &App{ffmpegPath: ffmpegPath, tempDir: tempDir, files: files, closed: make(chan struct{})}
	app.lastPing = time.Now()
	go app.watchHeartbeat()
	return app
}

func (a *App) Closed() <-chan struct{} {
	return a.closed
}

func (a *App) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/" && r.Method == http.MethodGet:
		a.serveIndex(w)
	case r.URL.Path == "/api/ping" && r.Method == http.MethodPost:
		if !a.sameOrigin(r) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		a.recordPing()
		w.WriteHeader(http.StatusNoContent)
	case r.URL.Path == "/api/process" && r.Method == http.MethodPost:
		if !a.sameOrigin(r) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		a.process(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (a *App) serveIndex(w http.ResponseWriter) {
	content, err := fs.ReadFile(a.files, "index.html")
	if err != nil {
		http.Error(w, "frontend is unavailable", http.StatusInternalServerError)
		log.Printf("read embedded frontend: %v", err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(content)
}

func (a *App) process(w http.ResponseWriter, r *http.Request) {
	if !a.beginTask() {
		http.Error(w, "server is shutting down", http.StatusServiceUnavailable)
		return
	}
	defer a.endTask()
	defer debug.FreeOSMemory()
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
	reader, err := r.MultipartReader()
	if err != nil {
		http.Error(w, "invalid or oversized upload", http.StatusBadRequest)
		return
	}
	requestDir, err := os.MkdirTemp(a.tempDir, "job-*")
	if err != nil {
		http.Error(w, "could not allocate temporary storage", http.StatusInternalServerError)
		log.Printf("create upload directory: %v", err)
		return
	}
	defer func() {
		if err := os.RemoveAll(requestDir); err != nil {
			log.Printf("clean temporary upload directory: %v", err)
		}
	}()

	var name, inputPath string
	values := make(map[string]string, 3)
	seenFile := false
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			http.Error(w, "invalid or oversized upload", http.StatusBadRequest)
			return
		}
		fieldName := part.FormName()
		if fieldName == "file" {
			if seenFile {
				http.Error(w, "multiple files are not allowed", http.StatusBadRequest)
				return
			}
			seenFile = true
			name = filepath.Base(strings.ReplaceAll(part.FileName(), "\\", "/"))
			if name == "." || name == "" || len(name) > 240 {
				http.Error(w, "invalid filename", http.StatusBadRequest)
				return
			}
			inputPath = filepath.Join(requestDir, "input"+filepath.Ext(name))
			input, err := os.OpenFile(inputPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if err != nil {
				http.Error(w, "could not store upload", http.StatusInternalServerError)
				return
			}
			_, copyErr := io.Copy(input, part)
			partCloseErr := part.Close()
			inputCloseErr := input.Close()
			if copyErr != nil {
				http.Error(w, "could not read upload", http.StatusBadRequest)
				return
			}
			if partCloseErr != nil || inputCloseErr != nil {
				http.Error(w, "could not store upload", http.StatusInternalServerError)
				return
			}
			continue
		}
		if part.FileName() != "" {
			http.Error(w, "unexpected file field", http.StatusBadRequest)
			return
		}
		if _, exists := values[fieldName]; exists {
			http.Error(w, "duplicate form field", http.StatusBadRequest)
			return
		}
		if fieldName != "operation" && fieldName != "target" && fieldName != "compress" {
			http.Error(w, "unexpected form field", http.StatusBadRequest)
			return
		}
		value, err := io.ReadAll(io.LimitReader(part, maxFormFieldBytes+1))
		partCloseErr := part.Close()
		if err != nil || partCloseErr != nil {
			http.Error(w, "invalid form field", http.StatusBadRequest)
			return
		}
		if len(value) > maxFormFieldBytes {
			http.Error(w, "form field is too large", http.StatusBadRequest)
			return
		}
		values[fieldName] = string(value)
	}
	if !seenFile {
		http.Error(w, "missing file", http.StatusBadRequest)
		return
	}

	ctx := r.Context()
	compress := false
	if value := values["compress"]; value != "" {
		compress, err = strconv.ParseBool(value)
		if err != nil {
			http.Error(w, "invalid compress option", http.StatusBadRequest)
			return
		}
	}
	result, err := media.Process(
		ctx,
		a.ffmpegPath,
		inputPath,
		name,
		requestDir,
		media.Operation(values["operation"]),
		values["target"],
		compress,
	)
	if err != nil {
		log.Printf("process %q: %v", name, err)
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	output, err := os.Open(result.Path)
	if err != nil {
		http.Error(w, "processing output unavailable", http.StatusInternalServerError)
		log.Printf("open output: %v", err)
		return
	}
	defer output.Close()
	info, err := output.Stat()
	if err != nil {
		http.Error(w, "processing output unavailable", http.StatusInternalServerError)
		return
	}
	disposition := mime.FormatMediaType("attachment", map[string]string{"filename": result.Filename})
	w.Header().Set("Content-Disposition", disposition)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if _, err := io.Copy(w, output); err != nil {
		log.Printf("write response for %q: %v", name, err)
	}
}

func (a *App) sameOrigin(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil || (host != "127.0.0.1" && host != "localhost") {
		return false
	}
	origin := r.Header.Get("Origin")
	return origin == "http://"+r.Host
}

func (a *App) watchHeartbeat() {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for now := range ticker.C {
		if a.expireIfIdle(now) {
			return
		}
	}
}

func (a *App) recordPing() {
	a.activityMu.Lock()
	defer a.activityMu.Unlock()
	if !a.shuttingDown {
		a.lastPing = time.Now()
	}
}

func (a *App) beginTask() bool {
	a.activityMu.Lock()
	defer a.activityMu.Unlock()
	if a.shuttingDown {
		return false
	}
	a.activeTasks++
	return true
}

func (a *App) endTask() {
	a.activityMu.Lock()
	defer a.activityMu.Unlock()
	a.activeTasks--
}

func (a *App) expireIfIdle(now time.Time) bool {
	a.activityMu.Lock()
	defer a.activityMu.Unlock()
	if a.shuttingDown || a.activeTasks > 0 || now.Sub(a.lastPing) <= heartbeatTimeout {
		return false
	}
	a.shuttingDown = true
	close(a.closed)
	return true
}
