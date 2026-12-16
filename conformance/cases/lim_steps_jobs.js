// limits: steps=3000
let n = 0;
function again() { n++; return Promise.resolve().then(again); }
await again();
