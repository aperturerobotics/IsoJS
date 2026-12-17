// Object spread and rest over shaped, deleted, large and empty sources, with
// a non-enumerable property skipped (ops.rs 2244), plus typed array and
// nullish element writes.
const u8 = new Uint8Array(4);
u8[1.5] = 3; u8[2] = 7; u8[-0] = 1;
console.log(Array.from(u8).join(), String(u8[1.5]));
for (const base of [null, undefined]) { try { const k = 1; base[k] = 2; } catch (e) { console.log(String(e)); } }
const o = { a: 1 };
Object.defineProperty(o, 'b', { value: 2, enumerable: false });
o.c = 3;
console.log(JSON.stringify({ x: 0, ...o }), JSON.stringify({ ...o }));
const d = { a: 1, b: 2, c: 3 }; delete d.a;
console.log(JSON.stringify({ ...d }), JSON.stringify({ z: 1, ...d }));
const big = {}; for (let i = 0; i < 20; i++) big['k' + i] = i;
console.log(Object.keys({ ...big }).length, Object.keys({ q: 1, ...big }).length);
const e0 = { a: 1 }; delete e0.a;
console.log(JSON.stringify({ ...e0 }), JSON.stringify({ w: 2, ...e0 }));
try { class A extends Error { x = 1; } const a = new A('m'); console.log(a.x, a.message); } catch (e) { console.log(String(e)); }
const { a: _a, ...restO } = o; console.log(JSON.stringify(restO));
const { k0, ...restBig } = big; console.log(Object.keys(restBig).length);
