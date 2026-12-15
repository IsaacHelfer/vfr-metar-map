package main

// Live aircraft (beta): positions from adsb.fi, with adsb.lol and
// airplanes.live as backups. Both are free for personal, non-commercial use, need no key and
// allow 1 request per second, so answers are cached for a few seconds and
// requests are spaced out.

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	adsbMu    sync.Mutex
	adsbLast  time.Time
	adsbCache = map[string]cached{}
)

type adsbAC struct {
	Hex    string   `json:"hex"`
	Flight string   `json:"flight,omitempty"`
	Reg    string   `json:"r,omitempty"`
	Type   string   `json:"t,omitempty"`
	Alt    any      `json:"alt_baro,omitempty"`
	GS     *float64 `json:"gs,omitempty"`
	Track  *float64 `json:"track,omitempty"`
	Lat    *float64 `json:"lat,omitempty"`
	Lon    *float64 `json:"lon,omitempty"`
	Seen   *float64 `json:"seen_pos,omitempty"`
	Cat    string   `json:"category,omitempty"`
}

func adsbHandler(w http.ResponseWriter, r *http.Request) {
	lastPing.Store(time.Now().Unix())
	q := r.URL.Query()
	lat, e1 := strconv.ParseFloat(q.Get("lat"), 64)
	lon, e2 := strconv.ParseFloat(q.Get("lon"), 64)
	dist, e3 := strconv.ParseFloat(q.Get("dist"), 64)
	if e1 != nil || e2 != nil || e3 != nil || math.Abs(lat) > 90 || math.Abs(lon) > 180 || !(dist > 0) {
		http.Error(w, "bad lat/lon/dist", http.StatusBadRequest)
		return
	}
	dist = math.Min(250, math.Ceil(dist))
	key := fmt.Sprintf("%.2f,%.2f,%.0f", lat, lon, dist)

	adsbMu.Lock()
	defer adsbMu.Unlock()
	if c, ok := adsbCache[key]; ok && time.Since(c.at) < 4*time.Second {
		writeJSON(w, c.body)
		return
	}
	urls := []string{
		// airplanes.live now asks for an API key, so the two keyless feeds go first.
		fmt.Sprintf("https://opendata.adsb.fi/api/v2/lat/%.4f/lon/%.4f/dist/%.0f", lat, lon, dist),
		fmt.Sprintf("https://api.adsb.lol/v2/lat/%.4f/lon/%.4f/dist/%.0f", lat, lon, dist),
		fmt.Sprintf("https://api.airplanes.live/v2/point/%.4f/%.4f/%.0f", lat, lon, dist),
	}
	var lastErr error
	for _, u := range urls {
		if wait := 1100*time.Millisecond - time.Since(adsbLast); wait > 0 {
			time.Sleep(wait)
		}
		adsbLast = time.Now()
		body, err := fetchADSB(u)
		if err != nil {
			lastErr = err
			continue
		}
		for k, c := range adsbCache {
			if time.Since(c.at) > time.Minute {
				delete(adsbCache, k)
			}
		}
		adsbCache[key] = cached{time.Now(), body}
		writeJSON(w, body)
		return
	}
	http.Error(w, lastErr.Error(), http.StatusBadGateway)
}

// fetchADSB gets one feed's answer and keeps only the fields the map uses.
func fetchADSB(u string) ([]byte, error) {
	req, _ := http.NewRequest("GET", u, nil)
	req.Header.Set("User-Agent", upstreamUA)
	resp, err := (&http.Client{Timeout: 8 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("aircraft feed answered %d", resp.StatusCode)
	}
	var in struct {
		AC       []adsbAC `json:"ac"`
		Aircraft []adsbAC `json:"aircraft"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 20<<20)).Decode(&in); err != nil {
		return nil, err
	}
	all := append(in.AC, in.Aircraft...)
	out := make([]adsbAC, 0, len(all))
	for _, a := range all {
		if a.Lat == nil || a.Lon == nil || (a.Seen != nil && *a.Seen > 60) {
			continue
		}
		a.Seen = nil
		out = append(out, a)
	}
	return json.Marshal(map[string]any{"ac": out})
}

// ---- Flight routes (beta) ----
// Departure and arrival airports by callsign from adsbdb.com (community
// route data, free). Airline flights are mostly covered; private flights
// usually aren't. Answers are cached for 6 hours.

var (
	routeMu    sync.Mutex
	routeCache = map[string]cached{}
	callRe     = regexp.MustCompile(`^[A-Z0-9]{2,8}$`)
)

func routeHandler(w http.ResponseWriter, r *http.Request) {
	cs := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("cs")))
	if !callRe.MatchString(cs) {
		http.Error(w, "bad callsign", http.StatusBadRequest)
		return
	}
	routeMu.Lock()
	c, ok := routeCache[cs]
	routeMu.Unlock()
	if ok && time.Since(c.at) < 6*time.Hour {
		writeJSON(w, c.body)
		return
	}
	req, _ := http.NewRequest("GET", "https://api.adsbdb.com/v0/callsign/"+cs, nil)
	req.Header.Set("User-Agent", upstreamUA)
	resp, err := (&http.Client{Timeout: 8 * time.Second}).Do(req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		body = []byte(`{"response":"unknown callsign"}`)
	default:
		http.Error(w, fmt.Sprintf("route lookup answered %d", resp.StatusCode), http.StatusBadGateway)
		return
	}
	routeMu.Lock()
	if len(routeCache) > 2000 {
		routeCache = map[string]cached{}
	}
	routeCache[cs] = cached{time.Now(), body}
	routeMu.Unlock()
	writeJSON(w, body)
}
