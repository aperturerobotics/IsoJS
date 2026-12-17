// limits: steps=200000 array=1000
// A sparse array's each walk spends a step for every hole it skips, as the
// reference's loop does, so a wide sparse array passes the step limit in
// one forEach call though it holds two elements.
const a = [];
a[0] = 1;
a[5000000] = 2;
let seen = 0;
a.forEach(() => { seen++; });
console.log('unreached', seen);
