package main

// Airspace outlines for "Highlight airspace", stored on this PC. Airspace only
// changes with the FAA's 28/56-day cycles, so each 3-degree square is fetched
// once per cycle (from the app's Vercel relay, which keeps its own copy) and
// saved under %LOCALAPPDATA%\VFRMetarMap\airspace. Offline chart downloads
// save the squares for the state too.

import (
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

const airspaceDeg = 3

var airspaceRelay = envOr("VFRMAP_AIRSPACE_URL", "https://vfr-metar-map.vercel.app/api/airspace")

// AIRAC cycles are 28 days; cycle 2601 started 22 Jan 2026.
var airacEpoch = time.Date(2026, 1, 22, 0, 0, 0, 0, time.UTC)

func airacCycle(t time.Time) int {
	return int(math.Floor(t.Sub(airacEpoch).Hours() / (28 * 24)))
}
func airacStart(c int) time.Time { return airacEpoch.Add(time.Duration(c) * 28 * 24 * time.Hour) }

var airspaceMu sync.Map // path -> *sync.Mutex, one fetch per square at a time

func airspacePath(svc string, x, y int) string {
	return filepath.Join(dataDir(), "airspace", fmt.Sprintf("%s_%d_%d.json", svc, x, y))
}

// airspaceSquare returns the saved square, fetching it if it's missing or from
// an older cycle. If the internet is down, an older copy is better than none.
func airspaceSquare(svc string, x, y int) ([]byte, error) {
	p := airspacePath(svc, x, y)
	m, _ := airspaceMu.LoadOrStore(p, &sync.Mutex{})
	m.(*sync.Mutex).Lock()
	defer m.(*sync.Mutex).Unlock()
	cyc := airacCycle(time.Now())
	st, err := os.Stat(p)
	if err == nil && !st.ModTime().Before(airacStart(cyc)) {
		return os.ReadFile(p)
	}
	body, ferr := fetchAirspace(svc, x, y, cyc)
	if ferr != nil {
		if old, rerr := os.ReadFile(p); rerr == nil {
			return old, nil
		}
		return nil, ferr
	}
	os.MkdirAll(filepath.Dir(p), 0o755)
	tmp := p + ".tmp"
	if os.WriteFile(tmp, body, 0o644) == nil {
		os.Rename(tmp, p)
	}
	return body, nil
}

func fetchAirspace(svc string, x, y, cyc int) ([]byte, error) {
	var last error
	for try := 0; try < 3; try++ {
		req, _ := http.NewRequest("GET", fmt.Sprintf("%s?svc=%s&x=%d&y=%d&c=%d", airspaceRelay, svc, x, y, cyc), nil)
		req.Header.Set("User-Agent", upstreamUA)
		resp, err := client.Do(req)
		if err == nil {
			body, rerr := io.ReadAll(io.LimitReader(resp.Body, 50<<20))
			resp.Body.Close()
			if rerr == nil && resp.StatusCode == http.StatusOK && len(body) > 0 && body[0] == '{' {
				return body, nil
			}
			err = fmt.Errorf("airspace relay: HTTP %d", resp.StatusCode)
			if rerr != nil {
				err = rerr
			}
		}
		last = err
		time.Sleep(time.Duration(try+1) * time.Second)
	}
	return nil, last
}

func airspaceHandler(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	svc := q.Get("svc")
	x, ex := strconv.Atoi(q.Get("x"))
	y, ey := strconv.Atoi(q.Get("y"))
	if (svc != "cls" && svc != "sua") || ex != nil || ey != nil || x*airspaceDeg < -180 || x*airspaceDeg > 180 || y*airspaceDeg < -90 || y*airspaceDeg > 90 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	body, err := airspaceSquare(svc, x, y)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	writeJSON(w, body)
}

// saveAirspace fetches every square covering b (used by offline downloads).
func saveAirspace(b bbox) (failed int) {
	for x := int(math.Floor(b.W / airspaceDeg)); x <= int(math.Floor(b.E/airspaceDeg)); x++ {
		for y := int(math.Floor(b.S / airspaceDeg)); y <= int(math.Floor(b.N/airspaceDeg)); y++ {
			for _, svc := range []string{"cls", "sua"} {
				if _, err := airspaceSquare(svc, x, y); err != nil {
					failed++
				}
			}
		}
	}
	return
}
