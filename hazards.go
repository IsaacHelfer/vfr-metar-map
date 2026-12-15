package main

import (
	"fmt"
	"io"
	"net/http"
	"time"
)

// AIRMET/SIGMET overlay (beta): SIGMETs and G-AIRMETs from aviationweather.gov,
// passed through as-is (their API doesn't allow calls from web pages).
func hazardsHandler(w http.ResponseWriter, r *http.Request) {
	urls := map[string]string{
		"sigmet":  "https://aviationweather.gov/api/data/airsigmet?format=json",
		"gairmet": "https://aviationweather.gov/api/data/gairmet?format=json",
	}
	kind := r.URL.Query().Get("kind")
	url, ok := urls[kind]
	if !ok {
		http.Error(w, "bad kind", http.StatusBadRequest)
		return
	}
	key := "hz:" + kind
	cacheMu.Lock()
	c, hit := cache[key]
	cacheMu.Unlock()
	if hit && time.Since(c.at) < 5*time.Minute {
		writeJSON(w, c.body)
		return
	}
	req, _ := http.NewRequest("GET", url, nil)
	req.Header.Set("User-Agent", upstreamUA)
	resp, err := client.Do(req)
	if err != nil {
		if hit {
			writeJSON(w, c.body)
			return
		}
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 20<<20))
	if err == nil && (resp.StatusCode == http.StatusNoContent || len(body) == 0) {
		body = []byte("[]")
	} else if err != nil || resp.StatusCode != http.StatusOK {
		if hit {
			writeJSON(w, c.body)
			return
		}
		http.Error(w, fmt.Sprintf("upstream %d", resp.StatusCode), http.StatusBadGateway)
		return
	}
	cacheMu.Lock()
	cache[key] = cached{time.Now(), body}
	cacheMu.Unlock()
	writeJSON(w, body)
}
