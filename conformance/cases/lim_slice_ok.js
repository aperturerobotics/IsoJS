// limits: slice=1000
let s = 0;
for (let i = 0; i < 1000; i++) { s += i; if (i % 100 == 0) await null; }
return s;
