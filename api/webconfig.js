// VFR METAR Map: settings for the web (iPad/iPhone) version served from this
// Vercel site. web/config.js loads this when the page isn't running inside the
// desktop app; /version.json is rewritten here too (the page polls it to
// update itself).
import { readFileSync } from "node:fs";
import { join } from "node:path";

export default function handler(req, res) {
  let v = "";
  try { v = readFileSync(join(process.cwd(), "VERSION"), "utf8").trim(); } catch (e) {}
  res.setHeader("Cache-Control", "public, max-age=0, s-maxage=60, stale-while-revalidate=60");
  if (req.query.json) return res.status(200).json({ version: v });
  res.setHeader("Content-Type", "text/javascript; charset=utf-8");
  return res.status(200).send(`window.VFR_WEB={version:${JSON.stringify(v)},adsbRelay:location.origin+"/api/adsb",api:location.origin};\n`);
}
