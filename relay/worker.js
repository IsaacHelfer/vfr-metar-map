// VFR METAR Map: aircraft relay for the iPad/web version.
// The free ADS-B feeds (adsb.fi, adsb.lol) don't allow calls from web pages,
// so this Cloudflare Worker asks them on the page's behalf.
// Use: GET https://<your-worker>.workers.dev/?lat=39.2&lon=-76.7&dist=60
// Free Cloudflare plan: 100,000 requests a day; the map uses about 450 an hour.

const ALLOWED_ORIGIN = "https://isaachelfer.github.io";

export default {
  async fetch(request, env, ctx) {
    const cors = {
      "Access-Control-Allow-Origin": ALLOWED_ORIGIN,
      "Access-Control-Allow-Methods": "GET, OPTIONS",
      "Content-Type": "application/json",
      "Cache-Control": "no-store",
    };
    if (request.method === "OPTIONS") return new Response(null, { headers: cors });

    const q = new URL(request.url).searchParams;
    const lat = Number(q.get("lat")), lon = Number(q.get("lon"));
    const dist = Math.min(250, Math.ceil(Number(q.get("dist"))));
    if (!isFinite(lat) || !isFinite(lon) || !(dist > 0) || Math.abs(lat) > 90 || Math.abs(lon) > 180) {
      return new Response(JSON.stringify({ error: "bad lat/lon/dist" }), { status: 400, headers: cors });
    }

    // Round so nearby requests share a short-lived cache entry (5 s).
    const key = new Request(`https://relay.cache/${lat.toFixed(2)}/${lon.toFixed(2)}/${dist}`);
    const cache = caches.default;
    const hit = await cache.match(key);
    if (hit) return new Response(hit.body, { headers: cors });

    const feeds = [
      `https://opendata.adsb.fi/api/v2/lat/${lat.toFixed(4)}/lon/${lon.toFixed(4)}/dist/${dist}`,
      `https://api.adsb.lol/v2/lat/${lat.toFixed(4)}/lon/${lon.toFixed(4)}/dist/${dist}`,
    ];
    for (const u of feeds) {
      try {
        const r = await fetch(u, { headers: { "User-Agent": "vfr-metar-map-relay" } });
        if (!r.ok) continue;
        const j = await r.json();
        const keep = ["hex", "flight", "r", "t", "alt_baro", "gs", "track", "lat", "lon", "category"];
        const ac = (j.ac || j.aircraft || [])
          .filter((a) => a.lat != null && a.lon != null && !(a.seen_pos > 60))
          .map((a) => Object.fromEntries(keep.filter((k) => a[k] != null).map((k) => [k, a[k]])));
        const body = JSON.stringify({ ac });
        ctx.waitUntil(cache.put(key, new Response(body, { headers: { "Cache-Control": "max-age=5" } })));
        return new Response(body, { headers: cors });
      } catch (e) {}
    }
    return new Response(JSON.stringify({ error: "aircraft feeds unreachable" }), { status: 502, headers: cors });
  },
};
