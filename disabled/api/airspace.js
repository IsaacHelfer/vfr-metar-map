// VFR METAR Map: airspace relay (PC and web). The FAA's ArcGIS service turns
// people away with "Too many requests" when a map loads lots of areas at once,
// so the app asks here for one 3-degree square at a time and Vercel's edge
// keeps each square for the whole AIRAC cycle (airspace only changes then).
//   &c=<cycle number> is added by the app so a new cycle gets fresh data.
//   /api/airspace?svc=cls|sua&x=-27&y=12   square from x*3 W, y*3 S
const SRC = "https://services6.arcgis.com/ssFJjBXIUyZDrSYZ/arcgis/rest/services/";
const SVC = { cls: ["Class_Airspace", "OBJECTID,LOCAL_TYPE,LOWER_VAL,NAME"], sua: ["Special_Use_Airspace", "OBJECTID,TYPE_CODE,NAME"] };
const T = 3;

export default async function handler(req, res) {
  res.setHeader("Access-Control-Allow-Origin", "*");
  res.setHeader("Access-Control-Allow-Methods", "GET, OPTIONS");
  if (req.method === "OPTIONS") return res.status(204).end();
  const s = SVC[req.query.svc], x = Number(req.query.x), y = Number(req.query.y);
  if (!s || !Number.isInteger(x) || !Number.isInteger(y) || Math.abs(x * T) > 180 || Math.abs(y * T) > 90)
    return res.status(400).json({ error: "need svc=cls|sua and whole-number x, y" });
  const out = [];
  try {
    for (let off = 0; off < 10000;) {
      const q = new URLSearchParams({ where: "1=1", geometry: `${x * T},${y * T},${x * T + T},${y * T + T}`, geometryType: "esriGeometryEnvelope", inSR: "4326", spatialRel: "esriSpatialRelIntersects", outSR: "4326", f: "geojson", geometryPrecision: "4", maxAllowableOffset: "0.002", outFields: s[1], resultOffset: String(off) });
      let j;
      for (let i = 0; ; i++) {
        const r = await fetch(SRC + s[0] + "/FeatureServer/0/query?" + q, { signal: AbortSignal.timeout(15000) });
        j = r.ok ? await r.json() : { error: { message: "HTTP " + r.status } };
        if (!j.error) break;
        if (i >= 2) throw new Error(j.error.message || "query failed");
        await new Promise((z) => setTimeout(z, 1500 * (i + 1)));
      }
      const fs = j.features || [];
      out.push(...fs);
      off += fs.length;
      if (!fs.length || !(j.exceededTransferLimit || (j.properties && j.properties.exceededTransferLimit))) break;
    }
  } catch (e) {
    res.setHeader("Cache-Control", "no-store");
    return res.status(502).json({ error: e.message });
  }
  // With c (the AIRAC cycle number) the URL changes every 28 days, so the copy
  // can be kept for the whole cycle; without it, a day.
  res.setHeader("Cache-Control", req.query.c ? "public, s-maxage=2592000, stale-while-revalidate=604800" : "public, s-maxage=86400, stale-while-revalidate=604800");
  return res.status(200).json({ type: "FeatureCollection", features: out });
}
