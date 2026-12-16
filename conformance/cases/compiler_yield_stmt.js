function* g() { yield* [1, 2]; yield; }
console.log([...g()])
