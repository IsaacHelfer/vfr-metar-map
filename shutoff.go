package main

// Shut-off switch (Isaac, 2026-12-17): while shutOff is true the app only
// shows a "temporarily offline" screen and makes no internet requests at all:
// no weather, charts, aircraft, airspace or update checks. To bring the app
// back, set shutOff to false and release a new version (installed copies then
// need that version installed by hand, since this one doesn't check for updates).

import "net/http"

const shutOff = true

const shutOffPage = `<!DOCTYPE html><html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1"><title>VFR METAR Map</title>
<style>body{background:#0b0e11;color:#e8edf2;font:18px "Segoe UI",system-ui,sans-serif;display:grid;place-items:center;min-height:100vh;margin:0;text-align:center}
h1{font-size:24px;margin:0 0 10px}p{color:#9aa4ad;margin:0 0 22px}button{font:600 16px inherit;color:#e8edf2;background:#1b2229;border:2px solid #4a535c;border-radius:8px;padding:10px 22px;cursor:pointer}</style>
</head><body><div><h1>VFR METAR Map is temporarily offline</h1><p>This version doesn't load any weather or maps.</p>
<button onclick="fetch('/api/quit',{method:'POST'}).finally(()=>window.close())">Close</button></div>
<script>setInterval(()=>fetch("/api/ping").catch(()=>{}),30000)</script></body></html>`

func shutOffMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write([]byte(shutOffPage))
	})
	mux.HandleFunc("/api/quit", quitHandler)
	mux.HandleFunc("/api/ping", func(w http.ResponseWriter, r *http.Request) {
		lastPing.Store(nowUnix())
		w.WriteHeader(http.StatusNoContent)
	})
	return mux
}
