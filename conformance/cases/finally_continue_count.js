let n = 0
for (let i = 0; i < 3; i++) { try { continue } finally { n++ } }
return n
