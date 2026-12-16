const log = [];
const u = new Uint8Array([1, 2, 3]);
const m = u.map((x, i) => { log.push('cb' + i); if (i === 0) u[2] = 9; return {valueOf() { log.push('vo' + i); return x * 2; }}; });
log.push([...m].join());
const f = u.filter((x, i) => { log.push('f' + x); return x > 1; });
log.push([...f].join());
log.push(u.reduceRight((a, x, i) => { log.push('r' + i + ':' + this); return a + x; }));
log.push(u.findLast(x => x < 3), u.findLastIndex(x => x > 100), u.some(x => x === 9), u.every(x => x));
try { new Uint8Array(0).reduce((a, b) => a); } catch (e) { log.push(e.message); }
try { u.map(1); } catch (e) { log.push(e.message); }
try { Uint8Array.prototype.map.call([1], x => x); } catch (e) { log.push(e.message); }
const g = new Int16Array([5]).map(() => ({valueOf() { throw new Error('late'); }}));
log
