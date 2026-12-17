// Tests read only for truthiness: &&, || and ! in if, while, for,
// do-while and ?: tests, and strict equality case tests in switch.
const log = [];
function t(name, v) {
  log.push(name);
  return v;
}
const vals = [0, -0, 1, NaN, '', 'a', null, undefined, true, false, {}, [], 1n, 0n];

function ifAnd(a, b) {
  if (t('a', a) && t('b', b)) return 'T';
  return 'F';
}
function ifOr(a, b) {
  if (t('a', a) || t('b', b)) return 'T';
  else return 'F';
}
function ifNot(a) {
  if (!t('a', a)) return 'T';
  return 'F';
}
function ifNotAnd(a, b) {
  if (!(t('a', a) && t('b', b))) return 'T';
  return 'F';
}
function ifNotOr(a, b) {
  if (!(t('a', a) || t('b', b))) return 'T';
  return 'F';
}
function ifMix(a, b, c) {
  if ((t('a', a) || t('b', b)) && !t('c', c)) return 'T';
  return 'F';
}
function ifOrAnd(a, b, c) {
  if (t('a', a) || (t('b', b) && t('c', c))) return 'T';
  return 'F';
}
function tern(a, b) {
  return t('a', a) && !t('b', b) ? 'T' : 'F';
}
function ifCmp(x) {
  if (x > 0 && x !== 3 || x === -1) return 'T';
  return 'F';
}
function ifNotCmp(x) {
  if (!(x > 0) || !(x <= 5)) return 'T';
  return 'F';
}
function ifEqOr(x) {
  if (x === 1 || x === 'b' || x !== x) return 'T';
  return 'F';
}
function value(a, b) {
  return [t('a', a) && t('b', b), t('a', a) || t('b', b), !t('a', a)];
}

const rows = [];
for (const a of vals) {
  for (const b of [0, 1, '', 'x', null, NaN]) {
    rows.push([ifAnd(a, b), ifOr(a, b), ifNot(a), ifNotAnd(a, b), ifNotOr(a, b),
      ifMix(a, b, a), ifMix(b, a, b), ifOrAnd(a, b, a), tern(a, b)].join(''));
  }
}
console.log(rows.join(' '));
console.log(log.join(''));
console.log(vals.map(v => ifCmp(v) + ifNotCmp(v) + ifEqOr(v)).join(' '));
console.log(ifCmp(3), ifCmp(-1), ifCmp(4), ifNotCmp(6), ifNotCmp(5), ifEqOr('b'), ifEqOr(1));
console.log(JSON.stringify(value(1, 0)), JSON.stringify(value(0, 'x')), JSON.stringify(value('', null)));

// Loops: the test runs before each pass, after a continue and on exit.
function loops(n) {
  const out = [];
  let i = 0;
  let j = 10;
  while (i < n && !(j <= 6)) {
    out.push('w' + i);
    i++;
    j--;
  }
  for (let k = 0; k < n || k === 7; k++) {
    if (k === 2) continue;
    out.push('f' + k);
    if (k > 7) break;
  }
  let d = 0;
  do {
    d++;
    if (d === 2) continue;
    out.push('d' + d);
  } while (d < n && d !== 4 || d === 5);
  let e = 0;
  do e++; while (!(e >= 3) && t('e', e));
  out.push('e' + e);
  outer: for (let a = 0; a < 3; a++) {
    for (let b = 0; !(b > 2) || a === 9; b++) {
      if (a === 1 && b === 1) continue outer;
      if (a === 2 || b === 2) break outer;
      out.push(a + '' + b);
    }
  }
  return out.join(',');
}
console.log(loops(0));
console.log(loops(3));
console.log(loops(8));

// A test that a jump lands inside: the ?: value feeds the comparison.
function joined(c, x) {
  if ((c ? x : 0) > 1 && !(c ? 0 : x)) return 'T';
  return 'F';
}
console.log(joined(1, 2), joined(1, 1), joined(0, 2), joined(0, 0), joined(1, NaN));

// Object operands: truthiness never converts, comparisons convert in order.
const o = { valueOf() { log.push('v'); return 2; } };
log.length = 0;
function objs(a) {
  if (!a || a > 1 && a !== o) return 'T';
  return 'F';
}
console.log(objs(o), objs(null), objs(5), log.join(''));

// switch: strict equality case tests.
function sw(x) {
  switch (x) {
    case 0: return 'zero';
    case 1: return 'one';
    case 'a': return 'str';
    case null: return 'null';
    case undefined: return 'undef';
    case NaN: return 'nan';
    case 1n: return 'big';
    case t('c', 7): return 'seven';
    default: return 'other';
  }
}
log.length = 0;
console.log(vals.concat([7, '7', '0', 2]).map(sw).join(' '), log.length);
function fall(x) {
  const out = [];
  switch (x) {
    case 1:
      out.push(1);
    case 2:
      out.push(2);
      break;
    default:
      out.push('d');
    case 4:
      out.push(4);
  }
  return out.join('');
}
console.log(fall(1), fall(2), fall(3), fall(4), fall('1'));
