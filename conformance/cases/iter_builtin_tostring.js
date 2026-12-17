const u = new URLSearchParams("a=1&b=2");
const h = new Headers({ x: "1" });
const its = [u.entries(), u.keys(), h.entries(), h.values(), [1].keys(), new Map().entries(), new Set().values(), "ab"[Symbol.iterator](), [1].values().map(x => x)];
for (const it of its) {
  try { console.log(String(it)); } catch (e) { console.log("S", e.name); }
  try { console.log(`${it}`); } catch (e) { console.log("T", e.name); }
  try { console.log(it + ""); } catch (e) { console.log("P", e.name); }
  try { console.log([it].join()); } catch (e) { console.log("J", e.name); }
}
