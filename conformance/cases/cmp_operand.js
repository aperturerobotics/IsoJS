// Comparisons fused with an integer, a local or a branch: >, >=, === and
// !== on numbers, NaN, -0, strings, BigInts, objects whose valueOf logs its
// order, symbols, undefined and null, cold and then warm.
const log = [];
const obj = (name, v) => ({ valueOf() { log.push(name); return v } });
const sym = Symbol.iterator;
const vals = [0, -0, 1, -1, 2.5, NaN, Infinity, '0', '1', 'b', '', 0n, 1n, true, false,
  null, undefined, sym, obj('o0', 0), obj('o1', 1), { v: 1 }, [1]];

function imm(x) {
  return [x > 0, x >= 0, x === 0, x !== 0, x > -1, x >= 1, x === 1, x !== -1];
}
function branch(x) {
  let s = '';
  if (x > 0) s += 'a';
  if (x >= 1) s += 'b';
  if (x === 0) s += 'c';
  if (x !== 1) s += 'd';
  if (x === 'b') s += 'e';
  if (x !== 'b') s += 'f';
  return s;
}
function locals(x, y) {
  return [x > y, x >= y, x === y, x !== y];
}
function localsBranch(x, y) {
  let s = '';
  while (x >= y) { s += 'w'; break; }
  if (x > y) s += 'g';
  if (x === y) s += 'h';
  if (x !== y) s += 'i';
  return s;
}
function localLeft(x, o) {
  return [x > o.v, x >= o.v, x === o.v, x !== o.v];
}
function localRight(o, y) {
  return [o.v > y, o.v >= y, o.v === y, o.v !== y];
}
function store(x, o) {
  let t = x;
  t = t === o.v;
  let u = x;
  u = u > o.v;
  return [t, u];
}
function sw(x) {
  switch (x) {
    case 0: return 'zero';
    case 1: return 'one';
    case -1: return 'minus';
    default: return 'other';
  }
}
function joined(x, c) {
  let s = '';
  if (x > (c ? 1 : 2)) s += 'j';
  if (x === (c ? 0 : -1)) s += 'k';
  if (x !== (c ? 'b' : 1)) s += 'l';
  return s;
}
function rem(x) {
  return x % 2 === 0;
}
const name = (v) => typeof v === 'symbol' ? 'sym' : typeof v === 'bigint' ? v + 'n' :
  typeof v === 'object' && v !== null ? JSON.stringify(v) : Object.is(v, -0) ? '-0' : String(v);
const out = [];
for (let round = 0; round < 3; round++) {
  log.length = 0;
  for (const x of vals) {
    const row = [name(x)];
    for (const f of [imm, branch, sw, rem, (v) => joined(v, true) + joined(v, false)]) {
      try { row.push(f(x)); } catch (e) { row.push(e.constructor.name); }
    }
    for (const y of [0, 1, '1', 1n, obj('r', 1)]) {
      for (const f of [locals, localsBranch]) {
        try { row.push(f(x, y)); } catch (e) { row.push(e.constructor.name); }
      }
      for (const f of [localLeft, localRight, store]) {
        try { row.push(f(x, { v: y })); } catch (e) { row.push(e.constructor.name); }
      }
    }
    if (round === 2) out.push(JSON.stringify(row));
  }
}
console.log(out.join('\n'));
console.log(log.length, log.join(','));
