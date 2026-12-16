#!/usr/bin/env node (
// The shebang line opens a bracket the scan never closes.
function main() {
  const out = [];
  /* a block comment
     over two lines */
  let a = 4;   let b = 1;
  /* one line */ out.push(a, b);
  let c = a++ / 2;
  out.push(c);
  let d = a++ / 2; let s = 'x\
y';
  out.push(d, s);
  let e = b++ / 2;   out.push(e);
  let f = (b++ / 2) + [1,
    2].length;
  out.push(f);
  let g = b++ / (1 + {
    k: 2 }.k);
  out.push(g, `t${a}u`);
  const bad = [
    '["a\\n\\t\\"\\\\\\/\\b\\f\\r", x]',
    '[true, false, null, 1.5e+3, -2E-2, 3e7, @]',
    '[1, 2e]', '[1.]', '[-]', '["\\u12"]', '["\\q"]', '["a', "['a']",
    '{"a": tru}', '[1, nul]', '["\\u0041\\u00e9", #]', '"\u0001"', '[[], {}, @]',
  ];
  for (const t of bad) {
    try { out.push(JSON.parse(t)); } catch (err) { out.push(String(err)); }
  }
  return out;
}
main()
