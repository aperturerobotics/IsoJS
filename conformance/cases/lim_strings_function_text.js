// limits: strings=400
// Function text conversion at the strings cap (ops.rs 2503).
const keep = [];
function fn() { return 1; }
for (let i = 0; i < 1000; i++) keep.push(String(fn));
