// A counted loop whose counter or limit is an object converts at the
// increment and at the comparison, which can end the loop or go on.
const out = [];
const t = (f) => { try { out.push(String(f())); } catch (e) { out.push('E ' + e.constructor.name + ': ' + e.message); } };
const num = (n) => ({valueOf() { out.push('n' + n); return n; }});
t(() => { let k = 0; const lim = 3; for (let i = 0; i < lim; i++) { k++; if (i === 1) i = num(10); } return k; });
t(() => { let k = 0; const lim = 30; for (let i = 0; i < lim; i++) { k++; if (i === 1) i = num(10); } return k; });
t(() => { let k = 0; const lim = 11; for (let i = 0; i <= lim; i++) { k++; if (i === 1) i = num(10); } return k; });
t(() => { let k = 0; const lim = num(3); for (let i = 0; i < lim; i++) { k++; } return k; });
t(() => { let k = 0; const lim = num(3); for (let i = 0; i < lim; i++) { k++; if (i === 0) i = num(1); } return k; });
t(() => { let k = 0; const lim = num(2); for (let i = 0; i < lim; i++) { k++; if (i === 0) i = num(5); } return k; });
t(() => { let k = 0; const lim = 3; for (let i = 0; i < lim; i++) { k++; if (i === 1) i = num(10n); } return k; });
t(() => { let k = 0; const lim = 3; for (let i = 0; i < lim; i++) { k++; if (i === 1) i = 'x'; } return k; });
t(() => { let k = 0; const lim = 3; for (let i = 0; i < lim; i++) { k++; if (i === 1) i = Symbol('s'); } return k; });
console.log(out.join('\n'));
