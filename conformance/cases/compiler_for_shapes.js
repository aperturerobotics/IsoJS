let s = 0
for (let i = 0; i < 3; i += 1) s += i
for (let i = 0; i < 3; i = i + 1) s += i
for (let i = 0, j = 1; i < 3; i++) s += j
for (let i = 0; i < 3; ++i) { const f = () => i; s += f() }
for (var v = 0; v < 2; v++) s++
for (let i = 0; 3 > i; i++) s++
for (let i = 0; i < 3; i++) { i += 0; s++ }
console.log(s)
