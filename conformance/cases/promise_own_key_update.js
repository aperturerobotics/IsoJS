// A promise given its own keys by Object.assign and defineProperty: writes and
// updates of those keys pass the reference's writable check, and an
// inherited read of a big array through Object.create still answers.
const p = Promise.resolve(1);
try { Object.assign(p, {x: 1}); console.log('assigned'); } catch (e) { console.log('assign', e.message); }
try { Object.defineProperty(p, 'y', {value: 1, writable: true}); console.log('defined'); } catch (e) { console.log('define', e.message); }
try { p.x = 2; console.log('wrote x'); } catch (e) { console.log('x', e.message); }
try { p.y = 3; console.log('wrote y'); } catch (e) { console.log('y', e.message); }
try { p.y += 3; console.log('upd y'); } catch (e) { console.log('y', e.message); }
const big = Array.from({length: 50000}, (_, i) => i * 2);
const ch = Object.create(big);
let n = 0; for (let i = 40000; i < 40010; i++) n += ch[i];
console.log(n);
p
