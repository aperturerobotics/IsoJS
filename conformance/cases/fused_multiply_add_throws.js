// A fused multiply-add on locals whose first product throws: a BigInt
// mixed with a number, or a Symbol, fails before the add.
const out = [];
const t = (f) => { try { out.push(String(f())); } catch (e) { out.push('E ' + e.constructor.name + ': ' + e.message); } };
t(() => { const a = 5n, b = 2, c = 1; return a * b + c; });
t(() => { const a = 5n, b = 2, c = 1; return c + a * b; });
t(() => { const a = 5n, b = 2, c = 1; return c - a * b; });
t(() => { const a = 5n, b = 2, c = 1; return a * b - c; });
t(() => { const a = 5n, b = 2, c = 3, d = 4; return a * b + c * d; });
t(() => { const a = 1, b = 2, c = 3n, d = 4; return a * b + c * d; });
t(() => { const a = Symbol('s'), b = 2, c = 1; return a * b + c; });
t(() => { const a = 2n, b = 3n, c = 1n, d = 4n; return a * b + c * d; });
t(() => { const a = 2n, b = 3n, c = 1; return a * b + c; });
t(() => { const a = '2', b = 3, c = 1; return a * b + c; });
console.log(out.join('\n'));
