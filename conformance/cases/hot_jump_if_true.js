// Local loops whose tests end in JumpIfTrue (! and the left side of ||)
// run whole in the hot loop; each operand kind takes or skips the jump, and
// an operand the hot loop cannot test leaves it mid-loop.
function kinds(n, p) {
  let s = 0;
  let u = null;
  let q = p;
  for (let i = 0; i < n; i++) {
    const r = i % 5;
    const b = r === 0;
    const z = r - 1;
    const nan = (r - 2) / (r - 2);
    if (!b) s += 1;
    if (b || z > 2) s += 10;
    if (!z) s += 100;
    if (z || nan > 0) s += 1000;
    if (!nan) s += 10000;
    if (!u) s += 100000;
    if (u || r === 3) s += 1000000;
    u = r === 2 ? undefined : null;
    if (!q) s += 10000000;
    q = i % 2;
  }
  return s;
}
console.log(kinds(0, 0), kinds(1, 0), kinds(7, 0), kinds(23, 1), kinds(23, ''), kinds(23, 'x'));

function negZero(n) {
  let s = 0;
  let z = -0;
  for (let i = 0; i < n; i++) {
    if (!z) s += 1;
    if (z || i > 1) s += 2;
    z = z === 0 ? 1 : -0;
  }
  return s;
}
console.log(negZero(5), negZero(6));

function whileOr(n) {
  let i = 0;
  let k = 0;
  let done = false;
  while (!done || k < 3) {
    k++;
    i += 2;
    done = i >= n;
  }
  return i + ':' + k;
}
console.log(whileOr(1), whileOr(10), whileOr(31));
