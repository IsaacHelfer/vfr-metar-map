// VFR METAR Map: heartbeat for uptime bots.
// GET https://vfr-metar-map.vercel.app/api/heartbeat
// Answers instantly with 200 and makes no outside calls: it only proves the
// Vercel side (and so the web app's relays) is up. For the state of every
// outside service, poll /api/health instead.
export default function handler(req, res) {
  res.setHeader("Access-Control-Allow-Origin", "*");
  res.setHeader("Cache-Control", "no-store");
  return res.status(200).json({
    status: "ok",
    app: "vfr-metar-map",
    time: new Date().toISOString(),
    ...(process.env.VERCEL_GIT_COMMIT_SHA && { commit: process.env.VERCEL_GIT_COMMIT_SHA.slice(0, 7) }),
    ...(process.env.VERCEL_REGION && { region: process.env.VERCEL_REGION }),
    health: "/api/health",
  });
}
