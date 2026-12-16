let n = 0
for (let i = 0; i < 10; i++) { if (i == 3) break; if (i == 1) continue; n += i }
for (let i = 0, j = 10; i < j; i++, j--) { if (j == 7) break; n++ }
n
