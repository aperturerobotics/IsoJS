// Optional chains and nullish defaults inside hot loops: the base may be
// an object, null, undefined or a primitive, and the default must keep
// every present value, falsy ones included.
const out = [];
const recs = [];
for (let i = 0; i < 12; i++) {
  recs.push(i % 3 === 0 ? { p: null } : i % 3 === 1 ? { p: { q: i } } : {});
}
let s = 0;
for (let r = 0; r < 120; r++) {
  const o = recs[r % 12];
  s += o.p?.q ?? 7;
}
out.push(s);

// A chain that stops at a null base is undefined, not null.
let undef = 0;
for (let r = 0; r < 120; r++) {
  const o = recs[r % 12];
  undef += o.p?.q === undefined ? 1 : 0;
}
out.push(undef);

// Falsy values survive ??, and nullish ones take the default.
const vals = [0, "", false, NaN, null, undefined, "x"];
const kept = [];
for (let i = 0; i < vals.length; i++) {
  const v = vals[i];
  kept.push(String(v ?? "d"));
}
out.push(kept.join(" "));

// Primitive bases read their prototype's properties.
const prims = ["abc", 12, true, null, undefined];
const lens = [];
for (let i = 0; i < prims.length; i++) {
  const b = prims[i];
  lens.push(String(b?.length) + ":" + String(b?.toFixed?.(1)));
}
out.push(lens.join(" "));

// Calls, element reads and deep chains short circuit as a whole.
const objs = [{ f() { return 1; }, a: [5], d: { e: { g: 2 } } }, null, { a: null, d: {} }];
const parts = [];
for (let i = 0; i < objs.length; i++) {
  const o = objs[i];
  parts.push([o?.f?.(), o?.a?.[0], o?.d?.e?.g, o?.d.e].map(String).join("/"));
}
out.push(parts.join(" "));

// A getter in the chain runs once per read and may throw.
let calls = 0;
const g = { get p() { calls++; return calls > 5 ? undefined : { q: calls }; } };
let t = 0;
for (let i = 0; i < 8; i++) {
  const o = g;
  t += o.p?.q ?? 100;
}
out.push(t, calls);
try {
  const bad = { get p() { throw new Error("getter"); } };
  for (let i = 0; i < 3; i++) {
    const o = i < 2 ? { p: { q: 1 } } : bad;
    t += o.p?.q ?? 0;
  }
} catch (e) {
  out.push(e.message, t);
}

// Reading a property of a nullish value without ?. still throws.
try {
  for (let i = 0; i < 3; i++) {
    const o = i < 2 ? { p: 1 } : null;
    t += o.p;
  }
} catch (e) {
  out.push(e.constructor.name, t);
}
console.log(out.join("|"));
