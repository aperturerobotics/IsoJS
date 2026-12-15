// A remainder with a zero result keeps the sign of the dividend.
function negZero(x) {
  return x === 0 && 1 / x < 0;
}
const a = -4;
const b = 2;
const o = { a: -6, b: 3 };
let k = -9;
console.log(negZero(a % b), negZero(-4 % 2), negZero(o.a % o.b), negZero([-4][0] % [2][0]));
console.log(negZero(k % 3), negZero(k % 9), negZero(a % 4), negZero(-0 % 5));
console.log(4 % 2, -5 % 2, 5 % -2, -7 % 4, 7.5 % 2, -7.5 % 2);
console.log(10 % 0, -10 % Infinity, Infinity % 3, 0 % -3);
let sum = 0;
for (let i = -10; i < 10; i++) {
  const r = i % 4;
  sum += r;
  if (r === 0 && negZero(r) !== i < 0) console.log("sign mismatch", i);
}
console.log(sum);
