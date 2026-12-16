// limits: steps=3000
function* g() { let i = 0; while (true) yield i++; }
for (const x of g()) {}
