// gc: on
// limits: heap=2000000
let n = 0;
for (let i = 0; i < 20000; i++) { const a = new Array(100).fill(i); n += a.length; }
n
