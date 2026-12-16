const o = { 1n: 2 }
class C { 2n() { return 3 } }
console.log(o[1], new C()[2]())
