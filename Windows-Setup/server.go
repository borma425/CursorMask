package main

import (
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
)

//go:embed ui
var frontend embed.FS

const projectWebsite = "https://borminto.com/"

type componentStatus struct {
	detail, state, color string
}

type viewState struct {
	SetupVersion    string   `json:"setup_version"`
	Platform        string   `json:"platform"`
	Path            string   `json:"path"`
	Candidates      []string `json:"candidates"`
	Logs            []string `json:"logs"`
	Busy            bool     `json:"busy"`
	CanInstall      bool     `json:"can_install"`
	CanOpen         bool     `json:"can_open"`
	Phase           string   `json:"phase"`
	Summary         string   `json:"summary"`
	Detail          string   `json:"detail"`
	CursorDetail    string   `json:"cursor_detail"`
	CursorState     string   `json:"cursor_state"`
	CursorColor     string   `json:"cursor_color"`
	NodeDetail      string   `json:"node_detail"`
	NodeState       string   `json:"node_state"`
	NodeColor       string   `json:"node_color"`
	ExtensionDetail string   `json:"extension_detail"`
	ExtensionState  string   `json:"extension_state"`
	ExtensionColor  string   `json:"extension_color"`
}

type setupSession struct {
	mu          sync.Mutex
	found       inventory
	path        string
	logs        []string
	busy        bool
	failure     string
	task        string
	gateways    *gatewayStore
	updating    bool
	updateReady chan struct{}
}

func platformLabel() string {
	osName := "Linux"
	if runtime.GOOS == "windows" {
		osName = "Windows"
	}
	arch := "x64"
	if runtime.GOARCH == "arm64" {
		arch = "ARM64"
	}
	return strings.ToUpper(osName + " / " + arch)
}

func (session *setupSession) view() viewState {
	session.mu.Lock()
	defer session.mu.Unlock()
	result := viewState{
		SetupVersion: setupVersion,
		Platform:     platformLabel(), Path: session.path, Candidates: []string{}, Logs: append([]string{}, session.logs...),
		Busy: session.busy, CanInstall: !session.busy && session.failure == "" && canInstall(session.found),
		CanOpen: !session.busy && len(session.found.cursors) == 1,
		Phase:   "missing", Summary: "Ready to configure", Detail: "Install only the components this PC needs.",
	}
	cursor := componentStatus{"Cursor desktop app is missing", "Missing", "warn"}
	node := componentStatus{"Downloads only if setup needs it", "On demand", ""}
	extension := componentStatus{"Compatibility check runs before installation", "Pending", ""}
	for _, item := range session.found.cursors {
		result.Candidates = append(result.Candidates, item.root)
	}
	if session.found.node.version != "" {
		node = componentStatus{session.found.node.version + " with npm available", "Detected", "good"}
	}
	switch len(session.found.cursors) {
	case 0:
		if result.Path != "" && session.failure != "" {
			cursor = componentStatus{"Review the selected installation folder", "Review", "warn"}
		}
	case 1:
		item := session.found.cursors[0]
		cursor = componentStatus{"Version " + item.version, "Detected", "good"}
		if result.Path == "" {
			result.Path = item.root
		}
		switch item.state {
		case patched:
			extension = componentStatus{"Version " + item.extension + " will be reused", "Installed", "good"}
			result.Phase, result.Summary, result.Detail = "ready", "Existing setup detected", "Open Cursor to verify a model reply or continue working."
			if session.found.node.version == "" {
				node = componentStatus{"Existing Cursor++ runs inside Cursor", "Optional", ""}
			}
		case partial:
			extension = componentStatus{"Existing patch or extension needs inspection", "Review", "warn"}
			result.Phase, result.Summary, result.Detail = "review", "Review this installation", "A previous setup may be incomplete. Open Cursor to inspect it."
		}
	default:
		cursor = componentStatus{fmt.Sprintf("%d copies found. Choose an installation folder.", len(session.found.cursors)), "Choose", "warn"}
		result.Phase, result.Summary, result.Detail = "review", "Choose a Cursor copy", "Select a detected folder and scan it again."
	}
	if session.failure != "" {
		result.Phase, result.Summary, result.Detail = "review", "Setup needs attention", session.failure
	}
	if session.busy {
		result.Phase, result.Summary, result.Detail = "checking", session.task, "Progress appears in Setup activity."
		if len(session.found.cursors) == 0 {
			cursor = componentStatus{"Reading local installation folders", "Checking", "busy"}
			node = componentStatus{"Looking for a usable runtime", "Checking", "busy"}
		}
	}
	result.CursorDetail, result.CursorState, result.CursorColor = cursor.detail, cursor.state, cursor.color
	result.NodeDetail, result.NodeState, result.NodeColor = node.detail, node.state, node.color
	result.ExtensionDetail, result.ExtensionState, result.ExtensionColor = extension.detail, extension.state, extension.color
	return result
}

func (session *setupSession) log(message string) {
	if message == "" {
		return
	}
	if len(message) > 18000 {
		message = message[len(message)-18000:]
	}
	session.mu.Lock()
	defer session.mu.Unlock()
	session.logs = append(session.logs, message)
	if len(session.logs) > 35 {
		session.logs = session.logs[len(session.logs)-35:]
	}
}

func (session *setupSession) run(action, path string) bool {
	session.mu.Lock()
	if session.busy || session.updating || (action == "open" && len(session.found.cursors) != 1) {
		session.mu.Unlock()
		return false
	}
	if action == "install" && (!canInstall(session.found) || session.failure != "") {
		session.mu.Unlock()
		return false
	}
	targets := session.found.cursors
	session.failure = ""
	session.busy = true
	session.path = path
	switch action {
	case "install":
		session.task = "Installing missing components"
	case "open":
		session.task = "Opening Cursor"
	default:
		session.task = "Scanning this PC"
	}
	session.mu.Unlock()
	go func() {
		ctx := context.Background()
		var failure error
		var found inventory
		if action == "open" {
			failure = openCursor(targets[0])
			session.log("Use your own provider key inside the Cursor++ panel, then send a short chat to verify the connection.")
			for attempt := 0; failure == nil && attempt < 3; attempt++ {
				if localServiceReady(ctx) {
					session.log("The local Cursor++ server responded. Test a model reply in Cursor.")
					break
				}
				time.Sleep(time.Second)
			}
		} else {
			if action == "install" {
				failure = install(ctx, path, session.log)
				if failure == nil {
					session.log("Installation verified. Open Cursor to configure your provider and test a chat.")
				}
			} else {
				session.log("Checking installed Cursor, Node.js, and Cursor++.")
			}
			var scanError error
			found, scanError = scan(ctx, path)
			if failure == nil {
				failure = scanError
			}
			if action == "scan" && failure == nil && len(found.cursors) == 1 && found.cursors[0].state == patched {
				session.log("Cursor++ " + found.cursors[0].extension + " detected. Existing installation selected.")
				if localServiceReady(ctx) {
					session.log("Local Cursor++ server is responding.")
				}
			}
		}
		if failure != nil {
			session.log(failure.Error())
		}
		session.mu.Lock()
		defer session.mu.Unlock()
		if action != "open" {
			session.found = found
		}
		session.busy = false
		if failure != nil {
			session.failure = failure.Error()
		}
	}()
	return true
}

func createLocalHandler(session *setupSession, address, prefix string) http.Handler {
	files, _ := fs.Sub(frontend, "ui")
	fileServer := http.FileServer(http.FS(files))
	origin := "http://" + address
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != address || !strings.HasPrefix(r.URL.Path, prefix) {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		path := strings.TrimPrefix(r.URL.Path, prefix)
		if path == "api/update" || strings.HasPrefix(path, "api/update/") {
			serveSetupUpdate(session, origin, path, w, r)
			return
		}
		if path == "api/gateways" || strings.HasPrefix(path, "api/gateways/") {
			serveGateways(session.gateways, origin, path, w, r)
			return
		}
		if path == "api/state" && r.Method == http.MethodGet {
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(session.view())
			return
		}
		if strings.HasPrefix(path, "api/") {
			action := strings.TrimPrefix(path, "api/")
			if r.Method != http.MethodPost || r.Header.Get("Origin") != origin || r.Header.Get("X-Setup-Request") != "1" {
				http.Error(w, "Local setup request rejected.", http.StatusForbidden)
				return
			}
			if action == "website" {
				serveProjectWebsite(w, r, openDefaultBrowser)
				return
			}
			if action != "scan" && action != "install" && action != "open" {
				http.NotFound(w, r)
				return
			}
			var input struct{ Path string }
			if err := json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&input); err != nil || len(input.Path) > 4096 || strings.ContainsRune(input.Path, 0) {
				http.Error(w, "Invalid installation folder.", http.StatusBadRequest)
				return
			}
			if !session.run(action, strings.TrimSpace(input.Path)) {
				http.Error(w, "Finish the current check or review the selected installation first.", http.StatusConflict)
				return
			}
			w.WriteHeader(http.StatusAccepted)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.NotFound(w, r)
			return
		}
		http.StripPrefix(strings.TrimSuffix(prefix, "/"), fileServer).ServeHTTP(w, r)
	})
}

func serveProjectWebsite(w http.ResponseWriter, r *http.Request, open func(string) error) {
	if r.URL.RawQuery != "" || r.URL.ForceQuery || r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
		http.Error(w, "The website action does not accept parameters.", http.StatusBadRequest)
		return
	}
	if err := open(projectWebsite); err != nil {
		http.Error(w, "Could not open your default browser. Visit borminto.com in your browser.", http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func runSetup() error {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer listener.Close()
	token := make([]byte, 24)
	if _, err = rand.Read(token); err != nil {
		return err
	}
	address := listener.Addr().String()
	prefix := "/" + hex.EncodeToString(token) + "/"
	url := "http://" + address + prefix
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	session := &setupSession{
		gateways:    &gatewayStore{path: filepath.Join(home, ".ccursor", "providers.json")},
		updateReady: make(chan struct{}),
	}
	session.run("scan", defaultCursorSelection())
	server := &http.Server{Handler: createLocalHandler(session, address, prefix), ReadHeaderTimeout: 4 * time.Second, IdleTimeout: 30 * time.Second}
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	defer server.Close()

	signalContext, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	windowDone, cleanup, err := startSetupWindow(url)
	if err != nil {
		return err
	}
	defer cleanup()
	select {
	case <-signalContext.Done():
		return nil
	case <-session.updateReady:
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		return server.Shutdown(ctx)
	case err := <-windowDone:
		for session.view().Busy {
			time.Sleep(400 * time.Millisecond)
		}
		return err
	case err := <-done:
		return err
	}
}

func main() {
	if err := runSetup(); err != nil {
		reportLaunchError(err.Error())
	}
}
