// limits: heap=3000000
// Appending to one string charges each new string and the text it adds,
// so a string grown past the heap limit ends the run.
let s = ""
for (let i = 0; i < 2000000; i++) s += "ab"
console.log(s.length)
