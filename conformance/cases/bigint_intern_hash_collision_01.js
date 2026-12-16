const K = 0xf1357aea2e62a9c5n, M = 1n << 64n, H = (M - K) * M
let hits = 0
for (let i = 0n; i < 3000n; i++) {
  const a = (1n << 40n) + i, b = H + (1n << 40n) + i + 1n
  const c = b - 1n + 1n, d = a * 1n
  if (c === b && d === a && b !== a) hits++
  if (i % 1000n === 0n) console.log(a, b)
}
for (let i = 0; i < 300000; i++) { let t = BigInt(i) * 99999999999999999999n }
for (let i = 0n; i < 3000n; i++) {
  const b = H + (1n << 40n) + i + 1n, a = (1n << 40n) + i
  if (b - a !== H + 1n) hits = -1
}
for (let i = 0; i < 300000; i++) { let t = BigInt(i) * 99999999999999999999n }
console.log(hits)
