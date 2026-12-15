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
      "X-Relay-Version": "4",
      "Access-Control-Expose-Headers": "X-Relay-Version",
    };
    if (request.method === "OPTIONS") return new Response(null, { headers: cors });

    const q = new URL(request.url).searchParams;
    const lat = Number(q.get("lat")), lon = Number(q.get("lon"));
    const dist = Math.min(250, Math.ceil(Number(q.get("dist"))));
    if (!isFinite(lat) || !isFinite(lon) || !(dist > 0) || Math.abs(lat) > 90 || Math.abs(lon) > 180) {
      return new Response(JSON.stringify({ error: "bad lat/lon/dist" }), { status: 400, headers: cors });
    }

    // Round so nearby requests share a cache entry. Fresh for 6 s; if the
    // feeds turn us away (they rate-limit busy Cloudflare addresses), the last
    // good answer is served for up to 10 minutes instead of an error.
    const key = new Request(`https://relay.cache/${lat.toFixed(1)}/${lon.toFixed(1)}/${dist}`);
    const cache = caches.default;
    const hit = await cache.match(key);
    const age = hit ? (Date.now() - Number(hit.headers.get("x-at") || 0)) / 1000 : Infinity;
    if (hit && age < 6) return new Response(hit.body, { headers: cors });

    // Two keyless feeds; start with a different one each time to spread load.
    const feeds = [
      `https://opendata.adsb.fi/api/v2/lat/${lat.toFixed(4)}/lon/${lon.toFixed(4)}/dist/${dist}`,
      `https://api.adsb.lol/v2/lat/${lat.toFixed(4)}/lon/${lon.toFixed(4)}/dist/${dist}`,
    ];
    if (Math.random() < 0.5) feeds.reverse();
    const tried = [];
    const keep = ["hex", "flight", "r", "t", "alt_baro", "gs", "track", "lat", "lon", "category"];
    for (let attempt = 0; attempt < 3; attempt++) {
      for (const u of feeds) {
        try {
          const r = await fetch(u, { headers: { "User-Agent": "vfr-metar-map-relay" } });
          if (!r.ok) { tried.push(`${new URL(u).host} ${r.status}`); continue; }
          const j = await r.json();
          const ac = (j.ac || j.aircraft || [])
            .filter((a) => a.lat != null && a.lon != null && !(a.seen_pos > 60))
            .map((a) => Object.fromEntries(keep.filter((k) => a[k] != null).map((k) => [k, a[k]])));
          const body = JSON.stringify({ ac });
          ctx.waitUntil(cache.put(key, new Response(body, { headers: { "Cache-Control": "max-age=600", "x-at": String(Date.now()) } })));
          return new Response(body, { headers: cors });
        } catch (e) { tried.push(`${new URL(u).host} ${e.message}`); }
      }
      await new Promise((r) => setTimeout(r, 1100)); // the feeds allow about 1 request a second
    }
    if (hit && age < 600) return new Response(hit.body, { headers: cors });
    return new Response(JSON.stringify({ error: "aircraft feeds unreachable", tried }), { status: 502, headers: cors });
  },
};
