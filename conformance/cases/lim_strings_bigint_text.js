// limits: strings=400
// BigInt to string conversion at the strings cap (ops.rs 2489).
const keep = [];
function fn() { return 1; }
for (let i = 0; i < 1000; i++) keep.push(String(10n ** 30n + BigInt(i)));
