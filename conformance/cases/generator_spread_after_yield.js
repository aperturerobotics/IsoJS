// Spreading a generator already suspended at a yield whose value it uses:
// the resume pushes undefined for that yield (vm.rs 6589).
function* g() { const x = yield 1; console.log('got', x); yield 2; yield x; }
const it = g(); it.next();
console.log([...it]);
function* h() { yield (yield 'a') + 'b'; }
const j = h(); j.next();
console.log([...j], [...j]);
try { const w = Object(Symbol.iterator); console.log({ [w]: 1 }); } catch (e) { console.log(e.constructor.name, e.message); }
