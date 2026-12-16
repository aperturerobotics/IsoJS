// gc: on
// limits: heap=2000000
let n = 0;
for (let i = 0; i < 2000; i++) { const u = new Uint8Array(65536); n += u.length; }
n
