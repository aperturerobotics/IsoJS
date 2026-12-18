// String(n) and n.toString(radix) format numbers into the string table's
// text block; each line checks the text and that later reads of it hold.
const out = [];
const log = (...a) => out.push(a.join(" "));

// Special values, signs and one character results.
const specials = [NaN, Infinity, -Infinity, 0, -0, 5, -5, 1.5, -0.25, 1e21, 1e-7, 123456789012345680000];
log("string", specials.map((n) => String(n)).join("|"));
log("ten", specials.map((n) => n.toString()).join("|"));
log("hex", specials.map((n) => n.toString(16)).join("|"));
log("char", String(7).length, (7).toString(36), (35).toString(36), typeof String(3));

// Text longer than the block's short cutoff and the stack buffer.
const two = (0.1).toString(2);
log("frac2", two.length, two.slice(0, 20), two.slice(-8));
log("big2", (1e21).toString(2).length, (Number.MAX_VALUE).toString(2).length, (-(2 ** 70)).toString(2).length);
log("max36", Number.MAX_VALUE.toString(36).length, (-Number.MIN_VALUE).toString(36).length);

// Radix conversion and bounds, including an object radix.
log("objradix", (255).toString({ valueOf() { return 16; } }), (255).toString("2"), (255).toString(undefined));
for (const r of [1, 37, NaN]) {
  try { (5).toString(r); } catch (e) { log("bad", r, e.constructor.name); }
}
try { Number.prototype.toString.call("5"); } catch (e) { log("recv", e.constructor.name); }

// Many strings in a row stay distinct after their blocks fill.
const keep = [];
for (let i = 0; i < 3000; i++) keep.push(String(i * 1.25), (i * 7).toString(16));
let sum = 0;
for (const s of keep) sum += s.length;
log("many", keep.length, sum, keep[0], keep[1], keep[2999], keep[5999], keep[4000] === String(2000 * 1.25));
const o = {};
o[String(12.5)] = 1;
o[(255).toString(16)] = 2;
log("keys", JSON.stringify(o), o["12.5"], o.ff);
console.log(out.join("\n"));
