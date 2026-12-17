const s = new Set([undefined]);
let n = 0;
for (let i = 0; i < 50; i++) { if (s.has()) n++; }
console.log(n, new Set([1]).has());
