# VFR METAR Map

A Windows app for a wall or desk monitor. Pick a US state and every airport there that reports a METAR glows on the FAA VFR sectional chart in its flight-category color: green VFR, blue MVFR, red IFR, magenta LIFR. Weather refreshes every 5 minutes from aviationweather.gov.

**Install:** download `VFR-METAR-Map-Setup.exe` from the latest [release](../../releases/latest). Installed copies update themselves from Settings > Updates.

## How it works

`VFR-METAR-Map.exe` is a small Go program. It serves the map page (`web/`, embedded in the exe) on `127.0.0.1:8765`, fetches METARs from aviationweather.gov for the page (their API doesn't allow browser cross-origin requests), and shows it in its own window using WebView2 (the Edge engine built into Windows), falling back to an Edge app window if WebView2 is missing. Sectional tiles come from the FAA's ArcGIS tile service; state outlines are from `us-atlas`.

## Web version (iPad, iPhone, any browser)

Live at **https://vfr-metar-map.vercel.app**. Vercel deploys `web/` on every push to `main`; on the web, `config.js` loads its settings and version from `/api/webconfig` (the desktop app skips that), and the same project serves the small relays in `api/`: weather (`/api/wx`), aircraft (`/api/adsb`), airspace (`/api/airspace`) and the health check (`/api/health`). The old GitHub Pages address, isaachelfer.github.io/vfr-metar-map, only redirects there.

## Build (Linux)

Needs Go 1.22+, `nsis` and `zip`.

    ./build.sh 1.3.1 IsaacHelfer/vfr-metar-map

Outputs `dist/VFR-METAR-Map.exe`, `dist/VFR-METAR-Map-Setup.exe` and a zip.

## Releasing an update

1. Add release notes in `release-notes/vX.Y.Z.md`.
2. Put `X.Y.Z` in the `VERSION` file and push to main. The Release workflow builds the app and installer and publishes the GitHub release with `VFR-METAR-Map-Setup.exe` attached.
3. Installed apps see it under Settings > Updates and install it silently into the same folder.
