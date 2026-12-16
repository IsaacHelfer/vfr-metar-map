// Vercel build for the web (iPad/iPhone) version, served from web/ at
// https://vfr-metar-map.vercel.app. Writes the web-only config and the
// version file the page polls to update itself. The desktop app embeds web/
// from git, where config.js stays empty, so it knows it isn't the web version.
import { readFileSync, writeFileSync } from "node:fs";

const v = readFileSync("VERSION", "utf8").trim();
// Same site as the relays, so they're plain /api/... paths.
writeFileSync("web/config.js", `window.VFR_WEB={version:${JSON.stringify(v)},adsbRelay:location.origin+"/api/adsb",api:location.origin};\n`);
writeFileSync("web/version.json", JSON.stringify({ version: v }) + "\n");
// Load config.js by version so an old cached copy is never used after an update.
const p = "web/index.html";
writeFileSync(p, readFileSync(p, "utf8").replace('src="config.js"', `src="config.js?v=${v}"`));
console.log("web build", v);
