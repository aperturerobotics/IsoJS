const out = []
for (const k in "abc") out.push(k)
for (const k in new String("de")) out.push(k)
for (const k in [1, , 3]) out.push(k)
console.log(out)
