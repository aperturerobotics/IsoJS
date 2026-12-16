function main() {
  const out = [];
  const t = (f) => { try { return f(); } catch (e) { return e.constructor.name + ':' + e.message + ':' + String(e.stack).split('\n')[1]; } };
  const N = (x) => [x];
  const D = (x) => new Date(x);
  out.push(D(6) / [4], [6] / D(4), D(7) % [4], [2] ** D(3), D(6) - [1], [6] * [2], D(9) & [3], [8] >>> D(1));
  out.push([1] <= D(2), D(3) <= [2], [1] >= [1], D(1) > [0], [1] < D(0), D(5) <= 6, [10] < [9], {} <= {}, [] >= {});
  const fn = function () {};
  out.push(t(() => fn - 1), t(() => fn * [2]), t(() => fn <= 1), t(() => [1] - fn));
  const seen = [];
  for (let i = [0]; i < 3; i++) seen.push(i);
  for (let i = D(1); i <= D(3); i++) seen.push(i);
  for (let i = 0; i < [2]; i++) seen.push('lim' + i);
  for (let i = 5; i > D(3); i--) seen.push('dn' + i);
  for (let i = 0; i <= {}; i++) seen.push('never');
  out.push(seen);
  out.push(t(() => { for (let i = fn; i < 3; i++) {} }));
  out.push(t(() => { for (let i = 0; i < fn; i++) {} }));
  out.push(t(() => { for (let i = {}; i < 3; i++) seen.push('nan'); return 'ok'; }));
  out.push(t(() => { null[[1]] = 1; }), t(() => { undefined[D(1)] = 1; }), t(() => null[[1]]));
  const o = {};
  o[[1, 2]] = 'a';
  o[D(0)] = 'b';
  o[{}] = 'c';
  out.push(Object.keys(o).length, o['1,2'], o['[object Object]']);
  const arr = [10, 20, 30, 40];
  const ik = [1];
  out.push(arr[ik], arr[ik + 1], arr[ik + 0]);
  arr[ik] += 5;
  arr[ik + 1] += 7;
  out.push(arr.join(), arr['11']);
  for (let j = 0; j < 2; j++) { const idx = N(j); arr[idx] += 1; arr[idx + 1] = 9; arr[idx + 0] *= 2; out.push(arr[idx + 0], arr[idx], arr[idx + 2]); }
  out.push(arr.join(), Object.keys(arr).length);
  const d = { [[1, 2]]: 1, [N(7)]: 2, [{}]: 3, [D(0)]: 4 };
  out.push(Object.keys(d).length);
  const a = 1, b = [2], c = {}, e = D(3), f = 4;
  out.push(a + b * c, b * c + a, a - b * c, b * c - a, b * c + e * b, b * e + c * b);
  out.push(t(() => a + b * fn), t(() => b * fn + a), t(() => a - b * fn), t(() => fn * b - a), t(() => b * fn + e * b), t(() => b * e + fn * b));
  out.push(a + b * e, b * e + a, a - b * e, b * e - a, b * e + e * b, b * f + e * a);
  out.push(t(() => { let g = fn; g++; return g; }), t(() => { let g = fn; g--; return g; }), t(() => -fn), t(() => ~fn), t(() => +fn));
  let q = [5]; q++; let r = D(5); r--; let s = {}; s++;
  out.push(q, r, s);
  return out;
}
main()
