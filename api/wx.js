// VFR METAR Map: weather relay for the web version, for Vercel (free).
// aviationweather.gov doesn't allow calls from web pages, so the page asks here.
// Vercel's edge keeps each answer for a couple of minutes, so many viewers
// share one upstream call.
//   /api/wx?state=VA            latest METARs for a state (last 3 hours)
//   /api/wx?bbox=S,W,N,E        METARs inside a box (Map view)
//   /api/wx?hz=sigmet|gairmet   SIGMETs, or G-AIRMET areas valid now
const UA = "vfr-metar-map (github.com/IsaacHelfer/vfr-metar-map)";
const KEEP = ["icaoId", "obsTime", "reportTime", "temp", "dewp", "wdir", "wspd", "wgst", "visib", "altim", "wxString", "rawOb", "lat", "lon", "name", "cover", "clouds", "fltCat", "vertVis"];

export default async function handler(req, res) {
  res.setHeader("Access-Control-Allow-Origin", "*");
  res.setHeader("Access-Control-Allow-Methods", "GET, OPTIONS");
  if (req.method === "OPTIONS") return res.status(204).end();
  const { state, bbox, hz } = req.query;
  let url, ttl = 120, slim = true;
  if (hz === "sigmet" || hz === "gairmet") {
    url = `https://aviationweather.gov/api/data/${hz === "sigmet" ? "airsigmet" : "gairmet"}?format=json`;
    ttl = 300; slim = false;
  } else if (typeof state === "string" && /^[A-Z]{2}$/.test(state)) {
    url = `https://aviationweather.gov/api/data/metar?format=json&hours=3&ids=@${state}`;
  } else if (typeof bbox === "string") {
    const v = bbox.split(",").map(Number);
    if (v.length !== 4 || v.some((n) => !isFinite(n)) || v[0] >= v[2] || v[1] >= v[3] || v[2] - v[0] > 15 || v[3] - v[1] > 20)
      return res.status(400).json({ error: "bad bbox" });
    url = `https://aviationweather.gov/api/data/metar?format=json&hours=3&bbox=${v.map((n) => n.toFixed(1)).join(",")}`;
  } else return res.status(400).json({ error: "need state, bbox or hz" });

  let last = "";
  for (let i = 0; i < 2; i++) {
    try {
      const r = await fetch(url, { headers: { "User-Agent": UA }, signal: AbortSignal.timeout(12000) });
      if (r.status === 204) return send(res, [], ttl);
      if (r.ok) {
        let j = await r.json();
        if (hz === "gairmet") j = j.filter((g) => g.forecastHour === 0 && g.geometryType === "AREA");
        if (slim && Array.isArray(j)) j = j.map((m) => Object.fromEntries(KEEP.filter((k) => m[k] != null).map((k) => [k, m[k]])));
        return send(res, j, ttl);
      }
      last = "HTTP " + r.status;
    } catch (e) { last = e.message; }
    await new Promise((r) => setTimeout(r, 1000));
  }
  res.setHeader("Cache-Control", "no-store");
  return res.status(502).json({ error: "aviationweather.gov unreachable: " + last });
}

function send(res, body, ttl) {
  res.setHeader("Cache-Control", `public, s-maxage=${ttl}, stale-while-revalidate=${ttl}`);
  return res.status(200).json(body);
}
