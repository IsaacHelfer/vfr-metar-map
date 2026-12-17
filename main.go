// VFR METAR Map: a small Windows app that shows live METAR flight categories
// for a chosen US state over FAA sectional chart tiles.
//
// It serves the embedded map page on localhost, fetches METARs from
// aviationweather.gov on the page's behalf (their API does not allow
// browser cross-origin requests), and opens the page in a full-screen
// Microsoft Edge app window. It exits shortly after that window is closed.
package main

import (
	"embed"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

//go:embed web
var webFS embed.FS

const (
	basePort   = 8765
	cacheTTL   = 2 * time.Minute
	idleExit   = 5 * time.Minute
	upstreamUA = "vfr-metar-map/1.0"
)

var stateRe = regexp.MustCompile(`^[A-Z]{2}$`)

type cached struct {
	at   time.Time
	body []byte
}

var (
	cacheMu  sync.Mutex
	cache    = map[string]cached{}
	lastPing atomic.Int64
	client   = &http.Client{Timeout: 25 * time.Second}
)

func metarHandler(w http.ResponseWriter, r *http.Request) {
	lastPing.Store(time.Now().Unix())
	st := r.URL.Query().Get("state")
	url := "https://aviationweather.gov/api/data/metar?format=json&hours=3&ids=@" + st
	if bb := r.URL.Query().Get("bbox"); bb != "" {
		// Map view mode (beta): every station inside south,west,north,east.
		key, q, ok := parseBBox(bb)
		if !ok {
			http.Error(w, "bad bbox", http.StatusBadRequest)
			return
		}
		st = key
		url = "https://aviationweather.gov/api/data/metar?format=json&hours=3&bbox=" + q
	} else if !stateRe.MatchString(st) {
		http.Error(w, "bad state", http.StatusBadRequest)
		return
	}
	cacheMu.Lock()
	c, ok := cache[st]
	cacheMu.Unlock()
	if ok && time.Since(c.at) < cacheTTL {
		writeJSON(w, c.body)
		return
	}
	req, _ := http.NewRequest("GET", url, nil)
	req.Header.Set("User-Agent", upstreamUA)
	resp, err := client.Do(req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 20<<20))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	if resp.StatusCode == http.StatusNoContent || len(body) == 0 {
		body = []byte("[]")
	} else if resp.StatusCode != http.StatusOK {
		http.Error(w, fmt.Sprintf("upstream %d", resp.StatusCode), http.StatusBadGateway)
		return
	}
	cacheMu.Lock()
	cache[st] = cached{time.Now(), body}
	cacheMu.Unlock()
	writeJSON(w, body)
}

// parseBBox checks "south,west,north,east" (degrees) and limits its size so
// a zoomed-out view can't ask for the whole country at once.
func parseBBox(s string) (key, q string, ok bool) {
	parts := strings.Split(s, ",")
	if len(parts) != 4 {
		return "", "", false
	}
	var v [4]float64
	for i, p := range parts {
		f, err := strconv.ParseFloat(strings.TrimSpace(p), 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return "", "", false
		}
		v[i] = math.Round(f*100) / 100
	}
	if v[0] < -90 || v[2] > 90 || v[1] < -180 || v[3] > 180 || v[0] >= v[2] || v[1] >= v[3] || v[2]-v[0] > 15 || v[3]-v[1] > 20 {
		return "", "", false
	}
	q = fmt.Sprintf("%.2f,%.2f,%.2f,%.2f", v[0], v[1], v[2], v[3])
	return "bbox:" + q, q, true
}

func writeJSON(w http.ResponseWriter, b []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(b)
}

func listen() (net.Listener, int, error) {
	for p := basePort; p < basePort+20; p++ {
		ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p))
		if err == nil {
			return ln, p, nil
		}
	}
	return nil, 0, fmt.Errorf("no free port near %d", basePort)
}

func findBrowser() string {
	cands := []string{}
	for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles", "LOCALAPPDATA"} {
		if d := os.Getenv(env); d != "" {
			cands = append(cands,
				filepath.Join(d, "Microsoft", "Edge", "Application", "msedge.exe"),
				filepath.Join(d, "Google", "Chrome", "Application", "chrome.exe"))
		}
	}
	for _, c := range cands {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return ""
}

func dataDir() string {
	d := os.Getenv("LOCALAPPDATA")
	if d == "" {
		d = os.TempDir()
	}
	return filepath.Join(d, "VFRMetarMap")
}

func main() {
	windowed := flag.Bool("windowed", false, "open in a window this time, whatever the Display setting says")
	kiosk := flag.Bool("kiosk", false, "hide buttons and lock the window full screen (Alt+F4 to quit)")
	state := flag.String("state", "", "two-letter state to show, e.g. MD")
	noOpen := flag.Bool("server-only", false, "only run the local server; don't open a window")
	flag.Parse()

	loadSettings()
	loadManifest()
	sub, _ := fs.Sub(webFS, "web")
	mux := http.NewServeMux()
	files := http.FileServer(http.FS(sub))
	mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Always revalidate so an updated app never shows an old cached page.
		w.Header().Set("Cache-Control", "no-cache")
		files.ServeHTTP(w, r)
	}))
	mux.HandleFunc("/api/metar", metarHandler)
	mux.HandleFunc("/api/update/check", updateCheckHandler)
	mux.HandleFunc("/api/update/install", updateInstallHandler)
	mux.HandleFunc("/api/update/progress", updateProgressHandler)
	mux.HandleFunc("/api/settings", settingsHandler)
	mux.HandleFunc("/tiles/", tileHandler)
	mux.HandleFunc("/api/offline", offlineHandler)
	mux.HandleFunc("/api/version", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(version)) })
	mux.HandleFunc("/api/quit", quitHandler)
	mux.HandleFunc("/api/adsb", adsbHandler)
	mux.HandleFunc("/api/route", routeHandler)
	mux.HandleFunc("/api/hazards", hazardsHandler)
	mux.HandleFunc("/api/airspace", airspaceHandler)
	mux.HandleFunc("/api/monitor", monitorHandler)
	mux.HandleFunc("/api/ping", func(w http.ResponseWriter, r *http.Request) {
		lastPing.Store(time.Now().Unix())
		w.WriteHeader(http.StatusNoContent)
	})

	ln, port, err := listen()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	url := fmt.Sprintf("http://127.0.0.1:%d/", port)
	q := ""
	if stateRe.MatchString(*state) {
		q = "state=" + *state
	}
	if *kiosk {
		if q != "" {
			q += "&"
		}
		q += "kiosk=1"
	}
	if q != "" {
		url += "?" + q
	}
	lastPing.Store(time.Now().Unix())
	if shutOff {
		mux = shutOffMux() // offline screen only; no internet requests
	}
	go http.Serve(ln, mux)

	if *noOpen {
		fmt.Println("Serving", url)
		select {}
	}

	browserPath = findBrowser()
	appURL = url
	kioskMode = *kiosk
	if *windowed {
		settings.Display = "windowed" // this launch only; not saved
	}
	// Prefer the app's own window (WebView2); fall back to an Edge app
	// window if the WebView2 runtime is missing.
	nativeWindow = true
	if runWindow(url, *kiosk) {
		os.Exit(0)
	}
	nativeWindow = false
	launchBrowser()

	// The page pings every 30 s; quit once it has been closed for a while.
	for {
		time.Sleep(15 * time.Second)
		if time.Since(time.Unix(lastPing.Load(), 0)) > idleExit {
			os.Exit(0)
		}
	}
}

func nowUnix() int64 { return time.Now().Unix() }
