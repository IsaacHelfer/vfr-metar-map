// Builds procs/<ICAO>.json (SIDs, STARs and instrument approaches drawn as
// lines) and procs/index.json from the FAA's free CIFP file (ARINC 424, new
// every 28 days). Run by .github/workflows/pages.yml, cached per cycle.
//   node scripts/procs.mjs FAACIFP18 site/procs
// Only airports with a SID or STAR are included, to keep the map readable.
import { readFileSync, writeFileSync, mkdirSync } from "node:fs";

const [src = "FAACIFP18", out = "site/procs"] = process.argv.slice(2);
const lines = readFileSync(src, "latin1").split(/\r?\n/);
const c = (l, a, b) => l.slice(a - 1, b); // 1-based columns, inclusive
const T = (l, a, b) => c(l, a, b).trim();

function ll(s) { // N37295594W077194677 -> [lat, lon]
  const m = /^([NS])(\d{2})(\d{2})(\d{4})([EW])(\d{3})(\d{2})(\d{4})$/.exec(s);
  if (!m) return null;
  const lat = (+m[2] + +m[3] / 60 + +m[4] / 360000) * (m[1] === "S" ? -1 : 1);
  const lon = (+m[6] + +m[7] / 60 + +m[8] / 360000) * (m[5] === "W" ? -1 : 1);
  return [+lat.toFixed(5), +lon.toFixed(5)];
}

// Fixes: enroute waypoints, navaids (VOR/DME, NDB), and per-airport terminal
// waypoints and runways.
const fix = new Map(); // "IDENT|REG" -> [lat, lon]
const term = new Map(); // "APT|IDENT" -> [lat, lon]
const apts = new Map(); // ICAO -> {ll, mv, rw:{}, sid:{}, star:{}, app:{}}
const apt = (id) => { if (!apts.has(id)) apts.set(id, { ll: null, mv: 0, rw: {}, sid: {}, star: {}, app: {} }); return apts.get(id); };

for (const l of lines) {
  if (!l.startsWith("SUSA")) continue;
  const sec = c(l, 5, 5);
  if (sec === "E" && c(l, 6, 6) === "A") { const p = ll(c(l, 33, 51)); if (p) fix.set(T(l, 14, 18) + "|" + T(l, 20, 21), p); }
  else if (sec === "D") { // D = VHF, DB = NDB
    const p = ll(c(l, 33, 51)) || ll(c(l, 56, 74));
    if (p) fix.set(T(l, 14, 17) + "|" + T(l, 20, 21), p);
  } else if (sec === "P") {
    const id = T(l, 7, 10), sub = c(l, 13, 13);
    if (c(l, 6, 6) === "N") { const p = ll(c(l, 33, 51)); if (p) term.set(id + "|" + T(l, 14, 17), p); continue; } // terminal NDB
    if (sub === "A") { const a = apt(id); a.ll = ll(c(l, 33, 51)); const mv = c(l, 52, 56); a.mv = (mv[0] === "W" ? -1 : 1) * (+mv.slice(1) / 10 || 0); }
    else if (sub === "C") { const p = ll(c(l, 33, 51)); if (p) term.set(id + "|" + T(l, 14, 18), p); }
    else if (sub === "G") {
      const p = ll(c(l, 33, 51)), brg = +c(l, 28, 31) / 10, rw = T(l, 14, 18).replace(/^RW/, "");
      if (p) { term.set(id + "|" + T(l, 14, 18), p); apt(id).rw[rw] = { ll: p, brg }; }
    }
  }
}
const where = (aptId, l) => { // fix in columns 30-38 of a procedure leg
  const idt = T(l, 30, 34); if (!idt) return null;
  const reg = T(l, 35, 36), sec = c(l, 37, 38).trim();
  if (sec.startsWith("P")) return term.get(aptId + "|" + idt) || fix.get(idt + "|" + reg) || null;
  return fix.get(idt + "|" + reg) || term.get(aptId + "|" + idt) || null;
};
const center = (aptId, l) => { // RF leg arc center, columns 107-112
  const idt = T(l, 107, 111); if (!idt) return null;
  return term.get(aptId + "|" + idt) || fix.get(idt + "|" + T(l, 112, 113)) || null;
};

// Rough arc from a to b around center o (RF legs), so curved RNP legs look curved.
function arc(a, b, o, dir) {
  const k = Math.cos(o[0] * Math.PI / 180);
  const ang = (p) => Math.atan2(p[0] - o[0], (p[1] - o[1]) * k);
  const r = Math.hypot(a[0] - o[0], (a[1] - o[1]) * k);
  let t0 = ang(a), t1 = ang(b);
  if (dir === "R") { while (t1 > t0) t1 -= 2 * Math.PI; } else { while (t1 < t0) t1 += 2 * Math.PI; }
  const n = Math.max(2, Math.ceil(Math.abs(t1 - t0) / 0.15)), pts = [];
  for (let i = 1; i < n; i++) { const t = t0 + (t1 - t0) * i / n; pts.push([+(o[0] + r * Math.sin(t)).toFixed(5), +(o[1] + r * Math.cos(t) / k).toFixed(5)]); }
  return pts;
}

// Procedure legs, grouped by procedure and transition.
const segs = new Map(); // key -> {a, kind, name, rt, tr, pts:[], fixes:[], done}
for (const l of lines) {
  if (!l.startsWith("SUSAP ") || c(l, 39, 39) !== "0" && c(l, 39, 39) !== "1") continue;
  const sub = c(l, 13, 13);
  if (sub !== "D" && sub !== "E" && sub !== "F") continue;
  const a = T(l, 7, 10), name = T(l, 14, 19), rt = c(l, 20, 20), tr = T(l, 21, 25);
  const key = [a, sub, name, rt, tr].join("|");
  let s = segs.get(key);
  if (!s) segs.set(key, s = { a, sub, name, rt, tr, pts: [], fixes: [], done: false });
  if (s.done) continue;
  const pt = c(l, 48, 49), p = where(a, l);
  if (pt === "RF" && p && s.pts.length) { const o = center(a, l); if (o) s.pts.push(...arc(s.pts[s.pts.length - 1], p, o, c(l, 44, 44))); }
  if (p && !/^(HA|HF|HM|PI)$/.test(pt) || p && !s.pts.length) {
    const last = s.pts[s.pts.length - 1];
    if (!last || last[0] !== p[0] || last[1] !== p[1]) { s.pts.push(p); s.fixes.push([s.pts.length - 1, T(l, 30, 34)]); }
  }
  if (sub === "F" && c(l, 43, 43) === "M") s.done = true; // missed approach point: stop there
}

// SID route types: 1/4/F runway transition, 2/5/M common, 3/6/S enroute.
// STAR: 1/4/7/F enroute, 2/5/8/M common, 3/6/9/S runway transition.
const SIDK = { 1: "rw", 4: "rw", F: "rw", T: "rw", 2: "co", 5: "co", M: "co", 3: "en", 6: "en", S: "en", V: "en" };
const STARK = { 1: "en", 4: "en", 7: "en", F: "en", 2: "co", 5: "co", 8: "co", M: "co", 3: "rw", 6: "rw", 9: "rw", S: "rw" };
for (const s of segs.values()) {
  if (s.pts.length < 2 && !(s.sub === "F")) continue;
  const A = apts.get(s.a); if (!A) continue;
  const seg = { k: "", t: s.tr, p: s.pts, f: s.fixes };
  if (s.sub === "D") { seg.k = SIDK[s.rt] || "co"; (A.sid[s.name] ||= []).push(seg); }
  else if (s.sub === "E") { seg.k = STARK[s.rt] || "co"; (A.star[s.name] ||= []).push(seg); }
  else { if (s.pts.length < 2) continue; seg.k = s.rt === "A" ? "tr" : "fi"; (A.app[s.name] ||= []).push(seg); }
}

mkdirSync(out, { recursive: true });
const index = {};
let n = 0, bytes = 0;
for (const [id, A] of apts) {
  if (!A.ll || (!Object.keys(A.sid).length && !Object.keys(A.star).length)) continue;
  const rw = {};
  for (const [k, v] of Object.entries(A.rw)) rw[k] = { p: v.ll, h: +((v.brg + A.mv + 360) % 360).toFixed(1) }; // true heading
  const body = JSON.stringify({ id, p: A.ll, rw, sid: A.sid, star: A.star, app: A.app });
  writeFileSync(`${out}/${id}.json`, body);
  index[id] = A.ll; n++; bytes += body.length;
}
writeFileSync(`${out}/index.json`, JSON.stringify(index));
console.log(`procedures: ${n} airports, ${(bytes / 1e6).toFixed(1)} MB`);
