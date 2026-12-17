// Data stores refuse cycles, but a Map, Set or WeakMap ends that check,
// so a cycle through one is legal and console shows it as [Circular].
const out = [];
const t = (f) => { try { out.push(String(f())); } catch (e) { out.push('E ' + e.constructor.name + ': ' + e.message); } };
t(() => { const m = new Map(); const o = {m}; m.set('o', o); console.log(o); return 'map'; });
t(() => { const s = new Set(); const o = {s}; s.add(o); console.log([o]); return 'set'; });
t(() => { const m = new Map(); m.set('self', m); console.log(m); return 'self'; });
t(() => { const m = new Map(); const o = {}; m.set(1, o); o.m = m; console.log(m); return 'late'; });
t(() => { const o = {}; const p = Promise.resolve(o); o.p = p; console.log(o); return 'promise'; });
t(() => { const w = new WeakMap(); const o = {w}; w.set(o, o); console.log(o); return 'weak'; });
console.log(out.join('\n'));
