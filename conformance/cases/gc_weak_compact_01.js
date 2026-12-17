// gc: on
const w = new WeakMap(); const ws = new WeakSet(); const keep = [];
for (let i = 0; i < 100; i++) { const o = {}; w.set(o, i); ws.add(o); if (i % 20 == 0) keep.push(o) }
let junk = 0;
for (let r = 0; r < 200; r++) { const a = []; for (let i = 0; i < 2000; i++) a.push({ i }); junk += a.length }
console.log(junk, keep.map((k) => w.get(k)), keep.every((k) => ws.has(k)));
