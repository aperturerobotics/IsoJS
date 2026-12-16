const out = [];
const s = new Set();
for (let i = 0; i < 100; i++) s.add(i);
const it = s.values();
out.push(it.next().value);
for (let i = 0; i < 80; i++) s.delete(i);
out.push(it.next().value, s.size);
for (const x of s) { if (x === 85) { for (let i = 86; i < 99; i++) s.delete(i); s.add(200); } out.push(x); }
const m = new Map();
for (let i = 0; i < 100; i++) m.set(i, i);
const mi = m.keys();
mi.next();
for (let i = 0; i < 80; i++) m.delete(i);
out.push(mi.next().value, m.size);
const w = new WeakMap(); const ks = [];
for (let i = 0; i < 50; i++) { const k = {}; ks.push(k); w.set(k, i); }
for (let i = 0; i < 40; i++) w.delete(ks[i]);
out.push(w.get(ks[45]), w.has(ks[1]));
out
