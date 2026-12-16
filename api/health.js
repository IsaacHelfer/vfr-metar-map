// VFR METAR Map: health check for uptime bots (e.g. a Discord monitor).
// GET https://vfr-metar-map.vercel.app/api/health
//
// Checks every outside service the desktop and web apps call, plus the web
// app's own pieces (GitHub Pages site and data files, the Vercel relays).
// HTTP 200 = ok or degraded (something optional is down), 503 = down (a core
// piece is broken: METARs, the map tiles, the web app, or its weather relay).
// Answers come from Vercel's edge cache (refreshed in the background every
// ~30 s), so a poll returns in milliseconds. Per-service results are cached ~60 s (and the slow-to-change or rate-limited services
// longer) so frequent polling doesn't load the free feeds. ?fresh=1 skips the
// cache for services that allow it.
//
// "optional" entries are listed with their own status but never change the
// overall status: feeds that refuse server checks, and the GitHub Pages weather
// snapshots, which are only a fallback since the web app reads /api/wx live
// (GitHub's 10-minute schedule is unreliable, so their age wanders).

const UA = "vfr-metar-map-health (github.com/IsaacHelfer/vfr-metar-map)";
const PAGES = "https://isaachelfer.github.io/vfr-metar-map";
const TIMEOUT = 5000;
const SLOW_MS = 3000;

// core: breaks the app if down. optional: a known-limited source, reported only.
const SERVICES = [
  { id: "aviationweather_metar", name: "aviationweather.gov METARs", core: true, ttl: 60,
    url: "https://aviationweather.gov/api/data/metar?format=json&ids=KDCA",
    used: "Airport weather (desktop + web)" },
  { id: "aviationweather_sigmet", name: "aviationweather.gov SIGMETs", ttl: 120,
    url: "https://aviationweather.gov/api/data/airsigmet?format=json",
    used: "AIRMET/SIGMET overlay" },
  { id: "aviationweather_gairmet", name: "aviationweather.gov G-AIRMETs", ttl: 300,
    url: "https://aviationweather.gov/api/data/gairmet?format=json&hazard=ifr",
    used: "AIRMET/SIGMET overlay" },
  { id: "faa_sectional_tiles", name: "FAA sectional chart tiles", core: true, ttl: 120,
    url: "https://tiles.arcgis.com/tiles/ssFJjBXIUyZDrSYZ/arcgis/rest/services/VFR_Sectional/MapServer/tile/8/97/73",
    used: "Base map + offline chart downloads" },
  { id: "faa_airspace", name: "FAA airspace (ArcGIS)", ttl: 300,
    url: "https://services6.arcgis.com/ssFJjBXIUyZDrSYZ/arcgis/rest/services/Class_Airspace/FeatureServer/0/query?where=1%3D0&returnCountOnly=true&f=json",
    json: (j) => !j.error, used: "Highlight airspace" },
  { id: "faa_special_use_airspace", name: "FAA special use airspace (ArcGIS)", ttl: 300,
    url: "https://services6.arcgis.com/ssFJjBXIUyZDrSYZ/arcgis/rest/services/Special_Use_Airspace/FeatureServer/0/query?where=1%3D0&returnCountOnly=true&f=json",
    json: (j) => !j.error, used: "Highlight airspace" },
  { id: "radar_iem", name: "Iowa State Mesonet radar tiles", ttl: 120,
    url: "https://mesonet.agron.iastate.edu/cache/tile.py/1.0.0/nexrad-n0q-900913/5/9/12.png",
    used: "Weather radar overlay" },
  { id: "adsb_fi", name: "adsb.fi", ttl: 60,
    url: "https://opendata.adsb.fi/api/v2/lat/39.0/lon/-77.0/dist/1",
    used: "Live aircraft (primary)" },
  { id: "adsb_lol", name: "adsb.lol", ttl: 60,
    url: "https://api.adsb.lol/v2/lat/39.0/lon/-77.0/dist/1",
    used: "Live aircraft (backup)" },
  { id: "airplanes_live", name: "airplanes.live", optional: true, ttl: 600,
    url: "https://api.airplanes.live/v2/point/39.0/-77.0/1",
    note401: "needs an API key now; desktop app tries it last",
    used: "Live aircraft (last resort, desktop)" },
  { id: "adsbdb", name: "adsbdb", ttl: 300,
    url: "https://api.adsbdb.com/v0/callsign/UAL1", okStatus: [200, 404],
    used: "Aircraft From/To" },
  { id: "planespotters", name: "Planespotters photos", optional: true, ttl: 600,
    note401: "refuses server-side checks; photos still load in viewers' browsers",
    url: "https://api.planespotters.net/pub/photos/hex/a0b1c2",
    used: "Aircraft photo" },
  { id: "ipapi", name: "ipapi.co", ttl: 1800, okStatus: [200],
    url: "https://ipapi.co/json/", json: (j) => !j.error,
    used: "First-open state guess (fallback)" },
  { id: "bigdatacloud", name: "BigDataCloud reverse geocode", ttl: 600,
    url: "https://api.bigdatacloud.net/data/reverse-geocode-client?latitude=39.0&longitude=-77.0&localityLanguage=en",
    used: "First-open state from location" },
  { id: "github_releases", name: "GitHub releases API", ttl: 900,
    url: "https://api.github.com/repos/IsaacHelfer/vfr-metar-map/releases/latest",
    used: "Desktop in-app updater" },
  { id: "google_fonts", name: "Google Fonts", optional: true, ttl: 1800,
    url: "https://fonts.googleapis.com/css2?family=Inter+Tight:wght@600&display=swap",
    used: "App font (falls back to system font)" },
];

const cache = new Map(); // id -> { at, result }
let lastFull = null;

async function timed(url, opts = {}, timeout = TIMEOUT) {
  const t0 = Date.now();
  const r = await fetch(url, { ...opts, headers: { "User-Agent": UA, ...(opts.headers || {}) },
    signal: AbortSignal.timeout(timeout), redirect: "follow" });
  return { r, ms: Date.now() - t0 };
}

function verdict(ok, ms, extra = {}, slow = SLOW_MS) {
  return { status: !ok ? "down" : ms > slow ? "degraded" : "ok", latency_ms: ms, ...extra };
}

async function checkService(s) {
  try {
    const { r, ms } = await timed(s.url);
    const okStatus = s.okStatus || [200, 204];
    let ok = okStatus.includes(r.status);
    let detail;
    if (ok && s.json) {
      try { ok = s.json(await r.json()); if (!ok) detail = "error in response body"; }
      catch { ok = false; detail = "bad JSON"; }
    } else {
      r.body?.cancel?.().catch(() => {});
    }
    if (!ok && (r.status === 401 || r.status === 403) && s.note401) detail = s.note401;
    if (!ok && r.status === 429) detail = "rate limited";
    return verdict(ok, ms, { http: r.status, ...(detail && { detail }) });
  } catch (e) {
    return { status: "down", latency_ms: null, http: null,
      detail: e.name === "TimeoutError" ? `timed out after ${TIMEOUT} ms` : e.message };
  }
}

// Reads the "t" timestamp at the start of a Pages data file without
// downloading the whole thing (metar.json is a few MB).
async function checkDataFile(name, okMin, downMin) {
  const url = `${PAGES}/data/${name}?t=${Date.now()}`;
  try {
    const { r, ms } = await timed(url, { headers: { Range: "bytes=0-199", "Accept-Encoding": "identity" } });
    const head = r.ok ? (await r.text()).slice(0, 200) : "";
    const m = head.match(/"t":"([^"]+)"/);
    const t = m ? Date.parse(m[1]) : Date.parse(r.headers.get("last-modified") || "");
    if (!r.ok || !isFinite(t)) return { status: "down", latency_ms: ms, http: r.status, detail: "file missing or unreadable" };
    const age = Math.round((Date.now() - t) / 60000);
    const status = age <= okMin ? "ok" : age <= downMin ? "degraded" : "down";
    return { status, latency_ms: ms, http: r.status, updated: new Date(t).toISOString(), age_min: age,
      ...(status !== "ok" && { detail: `snapshot is ${age} min old; only a fallback, the web app gets live data from /api/wx` }) };
  } catch (e) {
    return { status: "down", latency_ms: null, http: null, detail: e.message };
  }
}

async function checkPagesSite() {
  try {
    const { r, ms } = await timed(`${PAGES}/version.json?t=${Date.now()}`);
    if (!r.ok) return { status: "down", latency_ms: ms, http: r.status };
    const j = await r.json();
    return verdict(true, ms, { http: r.status, version: j.version });
  } catch (e) {
    return { status: "down", latency_ms: null, http: null, detail: e.message };
  }
}

// slow/timeout: the airspace relay rebuilds its cached square from the FAA
// after every deploy, which takes several seconds once; that's not an outage.
async function checkRelay(req, path, slow = SLOW_MS, timeout = TIMEOUT) {
  const host = req.headers["x-forwarded-host"] || req.headers.host;
  const proto = host && host.startsWith("localhost") ? "http" : "https";
  try {
    const { r, ms } = await timed(`${proto}://${host}${path}`, {}, timeout);
    let detail;
    if (!r.ok) { try { const j = await r.json(); detail = j.tried?.join(", ") || j.error; } catch {} }
    else r.body?.cancel?.().catch(() => {});
    return verdict(r.ok, ms, { http: r.status, ...(detail && { detail }) }, slow);
  } catch (e) {
    return { status: "down", latency_ms: null, http: null, detail: e.name === "TimeoutError" ? `timed out after ${timeout} ms` : e.message };
  }
}

async function cached(id, ttl, fresh, fn) {
  const hit = cache.get(id);
  // ?fresh=1 re-checks everything except the rate-limited services (ttl >= 15 min).
  const keep = fresh && ttl < 900 ? 0 : ttl;
  if (hit && Date.now() - hit.at < keep * 1000) {
    return { ...hit.result, cached: true, checked_at: new Date(hit.at).toISOString() };
  }
  const result = await fn();
  const at = Date.now();
  cache.set(id, { at, result });
  return { ...result, checked_at: new Date(at).toISOString() };
}

async function runChecks(req, fresh) {
  const jobs = [
    ...SERVICES.map((s) => cached(s.id, s.ttl, fresh, () => checkService(s)).then((r) => ({
      id: s.id, name: s.name, group: "external", core: !!s.core, optional: !!s.optional, used_for: s.used, ...r }))),
    cached("pages_site", 60, fresh, checkPagesSite).then((r) => ({
      id: "pages_site", name: "Web app (GitHub Pages)", group: "self", core: true, optional: false,
      used_for: "iPad/iPhone/web app", ...r })),
    cached("pages_metar_data", 60, fresh, () => checkDataFile("metar.json", 25, 60)).then((r) => ({
      id: "pages_metar_data", name: "Web app METAR snapshot", group: "self", core: false, optional: true,
      used_for: "Fallback weather for the web app", ...r })),
    cached("pages_hazards_data", 60, fresh, () => checkDataFile("hazards.json", 25, 60)).then((r) => ({
      id: "pages_hazards_data", name: "Web app AIRMET/SIGMET snapshot", group: "self", core: false, optional: true,
      used_for: "Fallback AIRMET/SIGMET for the web app", ...r })),
    cached("vercel_wx_relay", 60, fresh, () => checkRelay(req, "/api/wx?state=DC")).then((r) => ({
      id: "vercel_wx_relay", name: "Weather relay (Vercel /api/wx)", group: "self", core: true, optional: false,
      used_for: "Live METARs + AIRMET/SIGMET in the web app", ...r })),
    cached("vercel_airspace_relay", 300, fresh, () => checkRelay(req, "/api/airspace?svc=cls&x=-26&y=13", 10000, 12000)).then((r) => ({
      id: "vercel_airspace_relay", name: "Airspace relay (Vercel /api/airspace)", group: "self", core: false, optional: false,
      used_for: "Highlight airspace (cached FAA squares)", ...r })),
    cached("vercel_adsb_relay", 60, fresh, () => checkRelay(req, "/api/adsb?lat=39.0&lon=-77.0&dist=1")).then((r) => ({
      id: "vercel_adsb_relay", name: "ADS-B relay (Vercel /api/adsb)", group: "self", core: false, optional: false,
      used_for: "Live aircraft in the web app", ...r })),
  ];
  const services = await Promise.all(jobs);

  const counted = services.filter((s) => !s.optional);
  const coreDown = counted.filter((s) => s.core && s.status === "down");
  const anyBad = counted.filter((s) => s.status !== "ok");
  const status = coreDown.length ? "down" : anyBad.length ? "degraded" : "ok";
  const tally = { ok: 0, degraded: 0, down: 0 };
  for (const s of services) tally[s.status]++;

  return {
    status,
    app: "vfr-metar-map",
    version: services.find((s) => s.id === "pages_site")?.version || null,
    checked_at: new Date().toISOString(),
    summary: { total: services.length, ...tally,
      problems: anyBad.map((s) => `${s.name}: ${s.status}${s.detail ? ` (${s.detail})` : ""}`) },
    services,
  };
}

export default async function handler(req, res) {
  res.setHeader("Access-Control-Allow-Origin", "*");
  const fresh = req.query.fresh === "1";
  // Vercel's edge serves the last result instantly and re-runs the checks in
  // the background once it's over 30 s old, so pollers never wait on the
  // outside services (checked_at says how old the answer is).
  res.setHeader("Cache-Control", fresh ? "no-store" : "public, max-age=0, s-maxage=30, stale-while-revalidate=600");
  let body;
  if (!fresh && lastFull && Date.now() - lastFull.at < 30000) body = lastFull.body;
  else {
    body = await runChecks(req, fresh);
    lastFull = { at: Date.now(), body };
  }
  return res.status(body.status === "down" ? 503 : 200).json(body);
}
