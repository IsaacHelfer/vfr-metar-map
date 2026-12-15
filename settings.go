package main

// App settings that the launcher itself needs (the page keeps its own
// view preferences in localStorage). Stored in %LOCALAPPDATA%\VFRMetarMap.

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

type appSettings struct {
	Display string `json:"display"` // "fullscreen" (default) or "windowed"
}

var (
	setMu    sync.Mutex
	settings = appSettings{Display: "fullscreen"}

	browserMu    sync.Mutex
	browserCmd   *exec.Cmd
	browserPath  string
	appURL       string
	kioskMode    bool
	nativeWindow bool // true when running in the app's own WebView2 window
)

func settingsPath() string { return filepath.Join(dataDir(), "settings.json") }

func loadSettings() {
	b, err := os.ReadFile(settingsPath())
	if err == nil {
		json.Unmarshal(b, &settings)
	}
	if settings.Display != "windowed" {
		settings.Display = "fullscreen"
	}
}

func saveSettings() error {
	os.MkdirAll(dataDir(), 0o755)
	b, _ := json.MarshalIndent(settings, "", "  ")
	return os.WriteFile(settingsPath(), b, 0o644)
}

func settingsHandler(w http.ResponseWriter, r *http.Request) {
	setMu.Lock()
	defer setMu.Unlock()
	if r.Method == http.MethodPost {
		var in appSettings
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil {
			http.Error(w, "bad settings", http.StatusBadRequest)
			return
		}
		changed := false
		if in.Display == "fullscreen" || in.Display == "windowed" {
			changed = in.Display != settings.Display
			settings.Display = in.Display
		}
		if err := saveSettings(); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if changed && !nativeWindow {
			// Reopen the window in the new mode once this response is sent.
			go func() { time.Sleep(300 * time.Millisecond); relaunchBrowser() }()
		}
	}
	b, _ := json.Marshal(settings)
	writeJSON(w, b)
}

func launchBrowser() {
	browserMu.Lock()
	defer browserMu.Unlock()
	if browserPath == "" {
		exec.Command("rundll32", "url.dll,FileProtocolHandler", appURL).Start()
		return
	}
	args := []string{"--app=" + appURL, "--user-data-dir=" + filepath.Join(dataDir(), "browser"),
		"--no-first-run", "--no-default-browser-check", "--disable-features=Translate",
		"--hide-crash-restore-bubble"}
	setMu.Lock()
	full := settings.Display != "windowed"
	setMu.Unlock()
	if kioskMode {
		args = append(args, "--kiosk")
	} else if full {
		args = append(args, "--start-fullscreen")
	} else {
		// A normal, resizable window. Explicit size and position so Edge
		// doesn't reuse a full-screen placement saved in its profile.
		args = append(args, "--window-size=1280,800", "--window-position=80,60")
	}
	cmd := exec.Command(browserPath, args...)
	if cmd.Start() == nil {
		browserCmd = cmd
		go cmd.Wait()
	}
}

// relaunchBrowser closes the app's own Edge window (its private profile,
// not the user's normal browser) and opens it again with current settings.
func relaunchBrowser() {
	browserMu.Lock()
	if browserCmd != nil && browserCmd.Process != nil {
		// Close the whole Edge process tree of the app's private profile so
		// the new launch starts fresh instead of handing off to the old one.
		exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(browserCmd.Process.Pid)).Run()
		browserCmd.Process.Kill()
		browserCmd = nil
	}
	browserMu.Unlock()
	if browserPath == "" {
		return
	}
	time.Sleep(1500 * time.Millisecond)
	lastPing.Store(time.Now().Unix())
	launchBrowser()
}

// quitHandler closes the app from its exit button when it runs in an Edge
// window (the native window closes itself through appQuit instead).
func quitHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	w.WriteHeader(http.StatusNoContent)
	go func() {
		time.Sleep(200 * time.Millisecond)
		browserMu.Lock()
		if browserCmd != nil && browserCmd.Process != nil {
			exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(browserCmd.Process.Pid)).Run()
			browserCmd.Process.Kill()
		}
		browserMu.Unlock()
		os.Exit(0)
	}()
}

// monitorHandler: POST /api/monitor?power=off|on (sleep schedule, desktop only).
func monitorHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	switch r.URL.Query().Get("power") {
	case "off":
		monitorPower(false)
	case "on":
		monitorPower(true)
	default:
		http.Error(w, "bad power", http.StatusBadRequest)
		return
	}
	w.Write([]byte(`{"ok":true}`))
}
