const keys = n => Array.from({ length: n }, (_, i) => "k" + i)
for (const n of [1, 2, 3, 5, 8, 9, 12, 16, 17, 20]) { const o = Object.fromEntries(keys(n).map((k, i) => [k, i])); const s = JSON.stringify([o, o, Object.fromEntries(keys(n).reverse().map((k, i) => [k, i])), o]); const p = JSON.parse(s); console.log(n, Object.keys(p[0]).length, Object.keys(p[2])[0], p[3]["k" + (n - 1)]) }
