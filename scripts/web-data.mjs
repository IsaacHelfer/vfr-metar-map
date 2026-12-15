// Builds data/metar.json for the web (iPad) version: the latest METAR from
// every reporting station, grouped by state. Run by .github/workflows/pages.yml
// about every 10 minutes. Same aviationweather.gov query as the desktop app.
import { writeFileSync, mkdirSync } from "node:fs";
import { dirname } from "node:path";

const out = process.argv[2] || "site/data/metar.json";
const STATES = "AL AK AZ AR CA CO CT DE DC FL GA HI ID IL IN IA KS KY LA ME MD MA MI MN MS MO MT NE NV NH NJ NM NY NC ND OH OK OR PA RI SC SD TN TX UT VT VA WA WV WI WY PR".split(" ");
const KEEP = ["icaoId", "obsTime", "reportTime", "temp", "dewp", "wdir", "wspd", "wgst", "visib", "altim", "wxString", "rawOb", "lat", "lon", "name", "cover", "clouds", "fltCat", "vertVis"];
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

async function get(st) {
  const url = `https://aviationweather.gov/api/data/metar?format=json&hours=3&ids=@${st}`;
  for (let i = 0; i < 3; i++) {
    try {
      const r = await fetch(url, { headers: { "User-Agent": "vfr-metar-map (github.com/IsaacHelfer/vfr-metar-map)" } });
      if (r.status === 204) return [];
      if (r.ok) return await r.json();
      console.error(st, "HTTP", r.status);
    } catch (e) {
      console.error(st, e.message);
    }
    await sleep(2000 * (i + 1));
  }
  return null;
}

const s = {};
let failed = 0;
for (const st of STATES) {
  const data = await get(st);
  if (data === null) { failed++; continue; }
  const latest = {};
  for (const m of Array.isArray(data) ? data : []) {
    if (!m.icaoId || m.lat == null || m.lon == null) continue;
    const p = latest[m.icaoId];
    if (!p || (m.obsTime || 0) > (p.obsTime || 0)) latest[m.icaoId] = m;
  }
  s[st] = Object.values(latest).map((m) => Object.fromEntries(KEEP.filter((k) => m[k] != null).map((k) => [k, m[k]])));
  await sleep(250);
}
if (failed > 10) { console.error(`${failed} states failed; keeping the previous data`); process.exit(1); }
mkdirSync(dirname(out), { recursive: true });
writeFileSync(out, JSON.stringify({ t: new Date().toISOString(), s }));
console.log("stations:", Object.values(s).reduce((a, b) => a + b.length, 0), "failed states:", failed);

// AIRMET/SIGMET overlay (beta): current SIGMETs and G-AIRMETs (areas valid now).
async function hz(url) {
  try {
    const r = await fetch(url, { headers: { "User-Agent": "vfr-metar-map (github.com/IsaacHelfer/vfr-metar-map)" } });
    if (r.status === 204) return [];
    if (r.ok) return await r.json();
    console.error(url, "HTTP", r.status);
  } catch (e) { console.error(url, e.message); }
  return [];
}
const sigmet = await hz("https://aviationweather.gov/api/data/airsigmet?format=json");
const gairmet = (await hz("https://aviationweather.gov/api/data/gairmet?format=json")).filter((g) => g.forecastHour === 0 && g.geometryType === "AREA");
writeFileSync(dirname(out) + "/hazards.json", JSON.stringify({ t: new Date().toISOString(), sigmet, gairmet }));
console.log("sigmets:", sigmet.length, "g-airmets:", gairmet.length);
