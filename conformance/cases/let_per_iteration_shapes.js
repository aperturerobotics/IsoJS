// Each for iteration has its own copy of the head's let bindings.
const fs = []
for (let i = 0; i < 4; i++) { if (i === 1) continue; fs.push(() => i) }
for (let [a, b] = [0, 10]; a < 2; a++, b++) fs.push(() => a + b)
for (let i = 0, j = 5; (fs.push(() => i * j), i < 2); i++) {}
for (let i = 0; i < 2; i++) for (let k = 0; k < 2; k++) fs.push(() => '' + i + k)
const out = fs.map(f => f())
let w = []
for (let i = 0; i < 3; i++) { w.push(() => i); i++ }
out.push(w.map(f => f()))
return out
