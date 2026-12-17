// limits: heap=3000000
// Without collection, garbage alone never ends the run: each 4 MB
// string is garbage once its length is read, and the limit is
// measured against what stays reachable.
console.log("abcdefghij".repeat(400000).length)
console.log("abcdefghij".repeat(400000).length)
const rep = Function.prototype.call.bind(String.prototype.repeat, "abcdefghij")
console.log(rep(400000).length)
console.log(rep(400000).length)
const n = "abcdefghij".repeat(200000).length
console.log(n)
