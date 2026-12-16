package main

// Sectional chart tiles: served to the page from a disk cache under
// %LOCALAPPDATA%\VFRMetarMap\tiles, fetched from the FAA on a miss. Every
// tile viewed is kept, and whole states can be downloaded ahead of time.
// FAA sectionals are re-issued every 56 days, so cached tiles older than
// that are refreshed in the background the next time they're shown.

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

const (
	chartCycle  = 56 * 24 * time.Hour
	minTileZoom = 8
	maxTileZoom = 12
	avgTileKB   = 30 // rough average FAA sectional tile size, for estimates
)

var (
	// FAA sectional tile service (VFRMAP_TILE_URL overrides it for testing).
	faaTiles   = envOr("VFRMAP_TILE_URL", "https://tiles.arcgis.com/tiles/ssFJjBXIUyZDrSYZ/arcgis/rest/services/VFR_Sectional/MapServer/tile/")
	tileRe     = regexp.MustCompile(`^/tiles/(\d{1,2})/(\d{1,5})/(\d{1,5})$`)
	tileClient = &http.Client{Timeout: 30 * time.Second}
	refreshing sync.Map // tiles being refreshed in the background
)

func tilesDir() string { return filepath.Join(dataDir(), "tiles") }

func tilePath(z, y, x int) string {
	return filepath.Join(tilesDir(), strconv.Itoa(z), strconv.Itoa(y), strconv.Itoa(x)+".png")
}

// fetchTile downloads one tile and saves it. A 404 (outside chart coverage)
// is saved as an empty file so it isn't asked for again.
func fetchTile(z, y, x int) ([]byte, error) {
	req, _ := http.NewRequest("GET", fmt.Sprintf("%s%d/%d/%d", faaTiles, z, y, x), nil)
	req.Header.Set("User-Agent", upstreamUA)
	resp, err := tileClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var body []byte
	switch resp.StatusCode {
	case http.StatusOK:
		body, err = io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		if err != nil {
			return nil, err
		}
	case http.StatusNotFound:
		body = []byte{}
	default:
		return nil, fmt.Errorf("FAA tile server answered %d", resp.StatusCode)
	}
	p := tilePath(z, y, x)
	os.MkdirAll(filepath.Dir(p), 0o755)
	tmp := p + ".tmp"
	if os.WriteFile(tmp, body, 0o644) == nil {
		os.Rename(tmp, p)
	}
	return body, nil
}

func tileHandler(w http.ResponseWriter, r *http.Request) {
	m := tileRe.FindStringSubmatch(r.URL.Path)
	if m == nil {
		http.NotFound(w, r)
		return
	}
	z, _ := strconv.Atoi(m[1])
	y, _ := strconv.Atoi(m[2])
	x, _ := strconv.Atoi(m[3])
	if z < minTileZoom || z > maxTileZoom {
		http.NotFound(w, r)
		return
	}
	p := tilePath(z, y, x)
	var body []byte
	if st, err := os.Stat(p); err == nil {
		body, _ = os.ReadFile(p)
		if time.Since(st.ModTime()) > chartCycle {
			if _, busy := refreshing.LoadOrStore(p, true); !busy {
				go func() { fetchTile(z, y, x); refreshing.Delete(p) }()
			}
		}
	} else {
		var ferr error
		body, ferr = fetchTile(z, y, x)
		if ferr != nil {
			http.Error(w, ferr.Error(), http.StatusBadGateway)
			return
		}
	}
	if len(body) == 0 {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "max-age=86400")
	w.Write(body)
}

// ---- Whole-state downloads ----

type bbox struct{ S, W, N, E float64 }

type offState struct {
	Name  string    `json:"name"`
	BBox  bbox      `json:"bbox"`
	Tiles int       `json:"tiles"`
	Bytes int64     `json:"bytes"`
	Date  time.Time `json:"date"`
}

type offJob struct {
	State string `json:"state"`
	Done  int64  `json:"done"`
	Total int64  `json:"total"`
	Bytes int64  `json:"bytes"`
	Err   string `json:"error,omitempty"`
}

var (
	offMu     sync.Mutex
	offStates = map[string]*offState{}
	job       *offJob
	jobDone   atomic.Int64
	jobBytes  atomic.Int64
	jobCancel atomic.Bool
)

func manifestPath() string { return filepath.Join(tilesDir(), "states.json") }

func loadManifest() {
	b, err := os.ReadFile(manifestPath())
	if err == nil {
		json.Unmarshal(b, &offStates)
	}
}

func saveManifest() {
	os.MkdirAll(tilesDir(), 0o755)
	b, _ := json.MarshalIndent(offStates, "", "  ")
	os.WriteFile(manifestPath(), b, 0o644)
}

func lon2x(lon float64, z int) int { return int(math.Floor((lon + 180) / 360 * float64(int(1)<<z))) }
func lat2y(lat float64, z int) int {
	r := lat * math.Pi / 180
	return int(math.Floor((1 - math.Log(math.Tan(r)+1/math.Cos(r))/math.Pi) / 2 * float64(int(1)<<z)))
}

type tileID struct{ z, y, x int }

func tilesFor(b bbox) []tileID {
	var out []tileID
	for z := minTileZoom; z <= maxTileZoom; z++ {
		for x := lon2x(b.W, z); x <= lon2x(b.E, z); x++ {
			for y := lat2y(b.N, z); y <= lat2y(b.S, z); y++ {
				out = append(out, tileID{z, y, x})
			}
		}
	}
	return out
}

func validBBox(b bbox) bool {
	return b.S >= -60 && b.N <= 75 && b.S < b.N && b.W >= -180 && b.E <= -60 && b.W < b.E && (b.N-b.S)*(b.E-b.W) < 1200
}

func offlineHandler(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		// List saved states, the running job, and an estimate for ?n,s,e,w.
		offMu.Lock()
		resp := map[string]any{"states": offStates}
		if job != nil {
			j := *job
			j.Done, j.Bytes = jobDone.Load(), jobBytes.Load()
			resp["job"] = j
		}
		offMu.Unlock()
		q := r.URL.Query()
		if q.Has("s") {
			var b bbox
			b.S, _ = strconv.ParseFloat(q.Get("s"), 64)
			b.W, _ = strconv.ParseFloat(q.Get("w"), 64)
			b.N, _ = strconv.ParseFloat(q.Get("n"), 64)
			b.E, _ = strconv.ParseFloat(q.Get("e"), 64)
			if validBBox(b) {
				n := len(tilesFor(b))
				resp["estimate"] = map[string]int64{"tiles": int64(n), "bytes": int64(n) * avgTileKB * 1024}
			}
		}
		b, _ := json.Marshal(resp)
		writeJSON(w, b)
	case http.MethodPost:
		var in struct {
			State string `json:"state"`
			BBox  bbox   `json:"bbox"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil || !stateRe.MatchString(in.State) || !validBBox(in.BBox) {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		offMu.Lock()
		if job != nil && job.Err == "" && jobDone.Load() < job.Total {
			offMu.Unlock()
			http.Error(w, "A download is already running", http.StatusConflict)
			return
		}
		tiles := tilesFor(in.BBox)
		job = &offJob{State: in.State, Total: int64(len(tiles))}
		jobDone.Store(0)
		jobBytes.Store(0)
		jobCancel.Store(false)
		offMu.Unlock()
		go runDownload(in.State, in.BBox, tiles)
		writeJSON(w, []byte(`{"started":true}`))
	case http.MethodDelete:
		st := r.URL.Query().Get("state")
		if st == "cancel" {
			jobCancel.Store(true)
			writeJSON(w, []byte(`{"ok":true}`))
			return
		}
		offMu.Lock()
		s, ok := offStates[st]
		var others []bbox
		if ok {
			// Take it off the list right away; removing tens of thousands of
			// small files can take a while on Windows, so that runs in the
			// background. Tiles another saved state also covers are kept.
			delete(offStates, st)
			saveManifest()
			for _, o := range offStates {
				others = append(others, o.BBox)
			}
		}
		offMu.Unlock()
		if ok {
			go func() {
				keep := map[tileID]bool{}
				for _, b := range others {
					for _, t := range tilesFor(b) {
						keep[t] = true
					}
				}
				for _, t := range tilesFor(s.BBox) {
					if !keep[t] {
						os.Remove(tilePath(t.z, t.y, t.x))
					}
				}
			}()
		}
		writeJSON(w, []byte(`{"ok":true}`))
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func runDownload(state string, b bbox, tiles []tileID) {
	work := make(chan tileID)
	var wg sync.WaitGroup
	var failed atomic.Int64
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for t := range work {
				p := tilePath(t.z, t.y, t.x)
				st, err := os.Stat(p)
				if err == nil && time.Since(st.ModTime()) < chartCycle {
					jobBytes.Add(st.Size())
				} else {
					var body []byte
					var ferr error
					for try := 0; try < 3; try++ {
						if body, ferr = fetchTile(t.z, t.y, t.x); ferr == nil {
							break
						}
						time.Sleep(time.Duration(try+1) * time.Second)
					}
					if ferr != nil {
						failed.Add(1)
					}
					jobBytes.Add(int64(len(body)))
				}
				jobDone.Add(1)
			}
		}()
	}
	for _, t := range tiles {
		if jobCancel.Load() {
			break
		}
		work <- t
	}
	close(work)
	wg.Wait()
	if !jobCancel.Load() {
		saveAirspace(b) // airspace outlines for the state, so the highlight works offline too
	}
	offMu.Lock()
	defer offMu.Unlock()
	switch {
	case jobCancel.Load():
		job.Err = "Cancelled"
	case failed.Load() > int64(len(tiles))/50:
		job.Err = fmt.Sprintf("%d chart pieces couldn't be downloaded. Check the internet connection and try again.", failed.Load())
	default:
		offStates[state] = &offState{Name: state, BBox: b, Tiles: len(tiles), Bytes: jobBytes.Load(), Date: time.Now()}
		saveManifest()
		jobDone.Store(job.Total)
	}
}

func envOr(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}
