const out = [];
const a = new Float64Array([5, 1, 4, 2, 3, NaN, -0, 0]);
a.sort((x, y) => { out.push(x + ':' + y); return x - y; });
out.push(Array.from(a).join());
const b = Uint8Array.of(9);
out.push(b.sort((x, y) => { out.push('never'); return 0; }).join());
const c = new Int16Array([3, 1, 2]);
try { c.sort((x, y) => { if (x === 1 || y === 1) throw new Error('stop'); return x - y; }); } catch (e) { out.push(e.message); }
out.push(c.join());
const d = Uint8Array.of(3, 1, 2);
const e = d.toSorted((x, y) => { d[0] = 7; return y - x; });
out.push(d.join(), e.join(), e.constructor.name);
out.push(new BigInt64Array([3n, -1n, 2n]).sort((x, y) => (x < y ? -1 : 1)).join());
out.push(Uint8Array.of(1,2,3).sort(() => ({ valueOf() { return 1; } })).join());
out
