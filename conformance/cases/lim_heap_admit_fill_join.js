// limits: heap=3000000
// new Array(n) admits its holes before fill or join runs, so a backing past
// the limit ends the run before the join.
console.log("start")
const a = new Array(190000).fill("abcdefghij")
console.log("joined", a.join(",").length)
