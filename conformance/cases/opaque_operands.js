// Binary operators refuse an opaque operand (a function, promise,
// generator, iterator), as psychoscript's data_operands does; == compares
// objects by identity and nullish without coercion.
const out = [];
const t = (i, f) => { try { out.push([i, f()]); } catch (e) { out.push([i, e.name, e.message]); } };
const fn = () => 1, p = Promise.resolve(1), g = (function* () {})(), it = [1][Symbol.iterator]();
const mi = new Map().keys(), si = "ab"[Symbol.iterator](), h = [1].values().map((x) => x);
const ops = {
  add: (a, b) => a + b, sub: (a, b) => a - b, mul: (a, b) => a * b, div: (a, b) => a / b,
  mod: (a, b) => a % b, pow: (a, b) => a ** b, and: (a, b) => a & b, or: (a, b) => a | b,
  xor: (a, b) => a ^ b, shl: (a, b) => a << b, shr: (a, b) => a >> b, ushr: (a, b) => a >>> b,
  lt: (a, b) => a < b, gt: (a, b) => a > b, le: (a, b) => a <= b, ge: (a, b) => a >= b,
  eq: (a, b) => a == b, ne: (a, b) => a != b, seq: (a, b) => a === b, in: (a, b) => a in b,
  inst: (a, b) => a instanceof b,
};
const vals = { fn, p, g, it, mi, si, h, cls: class {}, bound: fn.bind(null), native: Math.max, ag: (async function* () {})() };
for (const [vn, v] of Object.entries(vals)) {
  for (const [on, op] of Object.entries(ops)) {
    t(`${vn} ${on} 1`, () => op(v, 1));
    t(`1 ${on} ${vn}`, () => op(1, v));
  }
  t(`${vn} == obj`, () => v == {});
  t(`${vn} == null`, () => v == null);
  t(`${vn} == "x"`, () => v == "x");
  t(`${vn} + ""`, () => v + "");
  t(`"" + ${vn}`, () => "" + v);
  t(`${vn} += 1`, () => { let x = v; x += 1; return x; });
  t(`${vn} -= 1`, () => { let x = v; x -= 1; return x; });
  t(`${vn}++`, () => { let x = v; x++; return x; });
  t(`-${vn}`, () => -v);
  t(`+${vn}`, () => +v);
  t(`~${vn}`, () => ~v);
  t(`!${vn}`, () => !v);
  t(`typeof ${vn}`, () => typeof v);
  t(`\`\${${vn}}\``, () => `${v}`);
  t(`String(${vn})`, () => String(v));
  t(`Number(${vn})`, () => Number(v));
  t(`${vn} ?? 1`, () => (v ?? 1) === v);
}
return out;
