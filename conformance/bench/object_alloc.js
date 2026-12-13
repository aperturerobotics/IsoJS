let n = 0
for (let i = 0; i < 100000; i++) { const o = { a: i, b: { c: i } }; n += o.b.c & 1 }
return n
