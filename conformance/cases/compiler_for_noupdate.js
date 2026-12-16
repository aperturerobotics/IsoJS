let n = 0
for (let i = 0; ; ) { if (i++ > 2) break; if (i == 1) continue; n++ }
for (;;) { break }
console.log(n)
