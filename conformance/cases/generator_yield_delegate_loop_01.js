function* g() { yield* [1, 2]; return 3 }
console.log([...g()].join())
function* h() { for (const x of [1]) { yield* [x, x] } }
console.log([...h()].join())
