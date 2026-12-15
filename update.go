package main

// In-app updates from GitHub Releases. Each release is tagged vX.Y.Z and
// carries the installer as an asset named VFR-METAR-Map-Setup.exe. The
// installer is run silently; it closes this app, updates the files in the
// same folder and starts the new version.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Set at build time: -ldflags "-X main.version=1.3.0 -X main.updateRepo=owner/name"
var (
	version    = "dev"
	updateRepo = ""
)

const setupAsset = "VFR-METAR-Map-Setup.exe"

type release struct {
	Tag     string `json:"tag_name"`
	Name    string `json:"name"`
	Body    string `json:"body"`
	HTMLURL string `json:"html_url"`
	Assets  []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
		Size int64  `json:"size"`
	} `json:"assets"`
}

type updateInfo struct {
	Current    string `json:"current"`
	Configured bool   `json:"configured"`
	Latest     string `json:"latest,omitempty"`
	Available  bool   `json:"available"`
	Notes      string `json:"notes,omitempty"`
	Page       string `json:"page,omitempty"`
	Error      string `json:"error,omitempty"`
	assetURL   string
}

var updMu sync.Mutex

// newer reports whether version a (e.g. "v1.4.0") is newer than b.
func newer(a, b string) bool {
	pa, pb := parts(a), parts(b)
	for i := 0; i < 3; i++ {
		if pa[i] != pb[i] {
			return pa[i] > pb[i]
		}
	}
	return false
}

func parts(v string) [3]int {
	var p [3]int
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	for i, s := range strings.SplitN(v, ".", 3) {
		n, _ := strconv.Atoi(strings.TrimFunc(s, func(r rune) bool { return r < '0' || r > '9' }))
		p[i] = n
	}
	return p
}

func checkUpdate() updateInfo {
	info := updateInfo{Current: version, Configured: updateRepo != ""}
	if !info.Configured {
		return info
	}
	req, _ := http.NewRequest("GET", "https://api.github.com/repos/"+updateRepo+"/releases/latest", nil)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", upstreamUA)
	resp, err := client.Do(req)
	if err != nil {
		info.Error = "Couldn't reach GitHub: " + err.Error()
		return info
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		info.Error = "No releases found. The repo may be private or have no releases yet."
		return info
	}
	if resp.StatusCode != http.StatusOK {
		info.Error = fmt.Sprintf("GitHub answered %d.", resp.StatusCode)
		return info
	}
	var rel release
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		info.Error = "Couldn't read the release info."
		return info
	}
	info.Latest = strings.TrimPrefix(rel.Tag, "v")
	info.Notes = rel.Body
	info.Page = rel.HTMLURL
	for _, a := range rel.Assets {
		if a.Name == setupAsset {
			info.assetURL = a.URL
		}
	}
	info.Available = newer(rel.Tag, version) && info.assetURL != ""
	return info
}

func updateCheckHandler(w http.ResponseWriter, r *http.Request) {
	b, _ := json.Marshal(checkUpdate())
	writeJSON(w, b)
}

type progress struct {
	State string `json:"state"` // idle, downloading, installing, error
	Got   int64  `json:"got"`
	Total int64  `json:"total"`
	Error string `json:"error,omitempty"`
}

var (
	progMu sync.Mutex
	prog   = progress{State: "idle"}
)

func setProg(f func(p *progress)) { progMu.Lock(); f(&prog); progMu.Unlock() }

func updateProgressHandler(w http.ResponseWriter, r *http.Request) {
	progMu.Lock()
	b, _ := json.Marshal(prog)
	progMu.Unlock()
	writeJSON(w, b)
}

// countWriter reports download progress as bytes are written.
type countWriter struct{}

func (countWriter) Write(b []byte) (int, error) {
	setProg(func(p *progress) { p.Got += int64(len(b)) })
	return len(b), nil
}

// updateInstallHandler starts the download in the background; the page
// polls /api/update/progress for the progress bar.
func updateInstallHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	if !updMu.TryLock() {
		writeJSON(w, []byte(`{"started":true}`)) // already running
		return
	}
	info := checkUpdate()
	if !info.Available {
		updMu.Unlock()
		http.Error(w, "No update available", http.StatusConflict)
		return
	}
	setProg(func(p *progress) { *p = progress{State: "downloading"} })
	go func() {
		defer updMu.Unlock()
		fail := func(msg string) { setProg(func(p *progress) { p.State, p.Error = "error", msg }) }
		dir := filepath.Join(dataDir(), "updates")
		os.MkdirAll(dir, 0o755)
		path := filepath.Join(dir, setupAsset)
		dl := &http.Client{Timeout: 10 * time.Minute}
		req, _ := http.NewRequest("GET", info.assetURL, nil)
		req.Header.Set("User-Agent", upstreamUA)
		resp, err := dl.Do(req)
		if err != nil || resp.StatusCode != http.StatusOK {
			fail("Download failed.")
			return
		}
		defer resp.Body.Close()
		setProg(func(p *progress) { p.Total = resp.ContentLength })
		f, err := os.Create(path)
		if err != nil {
			fail(err.Error())
			return
		}
		_, err = io.Copy(io.MultiWriter(f, countWriter{}), resp.Body)
		f.Close()
		if err != nil {
			fail("Download failed.")
			return
		}
		setProg(func(p *progress) { p.State = "installing" })
		// "start" goes through the Windows shell, so the installer's admin
		// prompt (UAC) appears. /S runs it silently into the current folder.
		if err := exec.Command("cmd", "/C", "start", "", path, "/S").Start(); err != nil {
			fail(err.Error())
		}
	}()
	writeJSON(w, []byte(`{"started":true}`))
}
