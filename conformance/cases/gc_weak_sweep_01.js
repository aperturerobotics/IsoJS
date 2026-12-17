// gc: on
const w = new WeakMap(); const ws = new WeakSet(); const keep = [];
for (let r = 0; r < 30; r++) {
  for (let i = 0; i < 3000; i++) { const o = {}; w.set(o, i); ws.add(o); if (i % 100 == 0) keep.push(o) }
  const junk = []; for (let i = 0; i < 20000; i++) junk.push({ i });
}
console.log(keep.length, w.get(keep[5]), ws.has(keep[7]));
