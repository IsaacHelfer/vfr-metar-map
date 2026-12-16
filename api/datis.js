// VFR METAR Map: digital ATIS relay (PC and web). Passes through the free
// community D-ATIS feed (atis.info, formerly datis.clowd.io), which covers the
// ~75 US airports that publish D-ATIS. Kept a minute at Vercel's edge.
//   /api/datis?a=KRIC   -> [{airport,type:"arr"|"dep"|"combined",code,datis,time}] or []
export default async function handler(req, res) {
  res.setHeader("Access-Control-Allow-Origin", "*");
  res.setHeader("Access-Control-Allow-Methods", "GET, OPTIONS");
  if (req.method === "OPTIONS") return res.status(204).end();
  const a = String(req.query.a || "").toUpperCase();
  if (!/^K[A-Z0-9]{3}$|^P[A-Z0-9]{3}$/.test(a)) return res.status(400).json({ error: "need a=ICAO" });
  try {
    const r = await fetch(`https://atis.info/api/${a}`, { headers: { "User-Agent": "vfr-metar-map (github.com/IsaacHelfer/vfr-metar-map)" }, signal: AbortSignal.timeout(8000) });
    const j = r.ok ? await r.json() : [];
    const list = Array.isArray(j) ? j.filter((x) => x && typeof x.datis === "string").map(({ airport, type, code, datis, time }) => ({ airport, type, code, datis, time })) : [];
    res.setHeader("Cache-Control", "public, s-maxage=60, stale-while-revalidate=60");
    return res.status(200).json(list);
  } catch (e) {
    res.setHeader("Cache-Control", "no-store");
    return res.status(502).json({ error: e.message });
  }
}
