// A conversion that meets accessors: a setter or getter at a converted
// offset, a valueOf or Symbol.toPrimitive getter returning a non-function,
// and valueOf or its getter throwing.
const out = [];
const t = (f) => { try { out.push(String(f())); } catch (e) { out.push('E ' + e.constructor.name + ': ' + e.message); } };
const num = (n) => ({valueOf() { out.push('n'); return n; }});
t(() => { const o = {set 1(v) { out.push('set ' + v); }}; const i = num(0); o[i + 1] = 5; return 'done'; });
t(() => { const o = [0, 0]; Object.defineProperty(o, 1, {set(v) { out.push('aset ' + v); }}); const i = num(0); o[i + 1] = 6; return 'done'; });
t(() => { const o = {get 1() { out.push('get'); return 3; }}; const i = num(0); const x = o[i + 1]; return x; });
t(() => { const o = {get valueOf() { out.push('g'); return 1; }, toString() { return '7'; }}; return 1 - o; });
t(() => { const o = {get valueOf() { out.push('g'); return 1; }}; return 1 - o; });
t(() => { const o = {get [Symbol.toPrimitive]() { out.push('tp'); return 5; }}; return 1 - o; });
t(() => { const o = {get [Symbol.toPrimitive]() { out.push('tp'); return {}; }}; return `${o}`; });
t(() => { const o = {get [Symbol.toPrimitive]() { return undefined; }, valueOf() { return 4; }}; return 1 - o; });
t(() => { const o = {valueOf() { throw new Error('boom'); }}; return 1 - o; });
t(() => { const o = {get valueOf() { throw new Error('getter boom'); }}; return 1 - o; });
console.log(out.join('\n'));
