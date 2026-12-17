// The stringify text may reach the 16 MiB bound exactly; the byte that
// passes it throws, whether a closing bracket or a toJSON result does.
const out = [];
const t = (f) => { try { out.push(String(f())); } catch (e) { out.push('E ' + e.constructor.name + ': ' + e.message); } };
const MAX = 1 << 24;
const s = (n) => 'x'.repeat(n);
t(() => JSON.stringify(s(MAX - 2)).length);
t(() => JSON.stringify(s(MAX - 1)).length);
t(() => JSON.stringify([s(MAX - 4)]).length);
t(() => JSON.stringify([s(MAX - 3)]).length);
t(() => JSON.stringify([[s(MAX - 5)]]).length);
t(() => JSON.stringify([[s(MAX - 4)]]).length);
t(() => JSON.stringify({a: s(MAX - 8)}).length);
t(() => JSON.stringify({a: s(MAX - 7)}).length);
t(() => JSON.stringify([s(MAX - 31), new Date(0)]).length);
t(() => JSON.stringify([s(MAX - 30), new Date(0)]).length);
t(() => JSON.stringify([s(MAX - 20), new Date(0)]).length);
t(() => JSON.stringify({a: s(MAX - 20), u: new URL('http://h/')}).length);
t(() => JSON.stringify([s(MAX - 6)], null, 1).length);
t(() => JSON.stringify([s(MAX - 5)], null, 1).length);
console.log(out.join('\n'));
