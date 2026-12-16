// gc: on
// limits: heap=2000000
let n = 0;
for (let i = 0; i < 20000; i++) { const s = ("abc" + i).repeat(50); n += s.length; }
n
