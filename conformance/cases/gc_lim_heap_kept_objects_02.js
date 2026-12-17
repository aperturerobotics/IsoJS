// gc: on
// limits: heap=1000000
// One more kept object than fits ends the run.
const k = []
for (let i = 0; i < 12500; i++) k.push({})
console.log(k.length)
