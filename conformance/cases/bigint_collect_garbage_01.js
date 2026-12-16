let s = 0n
for (let i = 0n; i < 400000n; i++) s += i * 1000000000000000000000000000000000000000n
console.log(s % 1000003n)
let a = []
for (let i = 0; i < 20000; i++) a.push(BigInt(i) ** 3n)
a = null
for (let i = 0; i < 200000; i++) { let t = BigInt(i) * 99999999999999999999n; if (i % 50000 == 0) console.log(t) }
