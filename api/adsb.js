// VFR METAR Map: aircraft relay for the iPad/web version, for Vercel (free).
// The free ADS-B feeds (adsb.fi, adsb.lol) don't allow calls from web pages and
// turn away Cloudflare's shared addresses, so this runs on Vercel instead.
// Use: GET https://<project>.vercel.app/api/adsb?lat=39.2&lon=-76.7&dist=60

// The web app is served from this same Vercel site now; GitHub Pages only redirects here.
const ALLOWED_ORIGIN = "https://vfr-metar-map.vercel.app";
const memo = new Map(); // last good answer per area, kept while this instance is warm

export default async function handler(req, res) {
  res.setHeader("Access-Control-Allow-Origin", ALLOWED_ORIGIN);
  res.setHeader("Access-Control-Allow-Methods", "GET, OPTIONS");
  res.setHeader("Access-Control-Expose-Headers", "X-Relay-Version");
  res.setHeader("X-Relay-Version", "vercel-1");
  res.setHeader("Cache-Control", "no-store");
  if (req.method === "OPTIONS") return res.status(204).end();

  const lat = Number(req.query.lat), lon = Number(req.query.lon);
  const dist = Math.min(250, Math.ceil(Number(req.query.dist)));
  if (!isFinite(lat) || !isFinite(lon) || !(dist > 0) || Math.abs(lat) > 90 || Math.abs(lon) > 180)
    return res.status(400).json({ error: "bad lat/lon/dist" });

  const key = `${lat.toFixed(1)}/${lon.toFixed(1)}/${dist}`;
  const hit = memo.get(key);
  if (hit && Date.now() - hit.at < 6000) return res.status(200).json(hit.body);

  const feeds = [
    `https://opendata.adsb.fi/api/v2/lat/${lat.toFixed(4)}/lon/${lon.toFixed(4)}/dist/${dist}`,
    `https://api.adsb.lol/v2/lat/${lat.toFixed(4)}/lon/${lon.toFixed(4)}/dist/${dist}`,
  ];
  if (Math.random() < 0.5) feeds.reverse();
  const keep = ["hex", "flight", "r", "t", "alt_baro", "gs", "track", "lat", "lon", "category"];
  const tried = [];
  for (let attempt = 0; attempt < 2; attempt++) {
    for (const u of feeds) {
      try {
        const r = await fetch(u, { headers: { "User-Agent": "vfr-metar-map-relay" }, signal: AbortSignal.timeout(6000) });
        if (!r.ok) { tried.push(`${new URL(u).host} ${r.status}`); continue; }
        const j = await r.json();
        const ac = (j.ac || j.aircraft || [])
          .filter((a) => a.lat != null && a.lon != null && !(a.seen_pos > 60))
          .map((a) => Object.fromEntries(keep.filter((k) => a[k] != null).map((k) => [k, a[k]])));
        const body = { ac };
        memo.set(key, { at: Date.now(), body });
        if (memo.size > 200) memo.delete(memo.keys().next().value);
        return res.status(200).json(body);
      } catch (e) { tried.push(`${new URL(u).host} ${e.message}`); }
    }
    await new Promise((r) => setTimeout(r, 1100));
  }
  if (hit && Date.now() - hit.at < 600000) return res.status(200).json(hit.body);
  return res.status(502).json({ error: "aircraft feeds unreachable", tried });
}
