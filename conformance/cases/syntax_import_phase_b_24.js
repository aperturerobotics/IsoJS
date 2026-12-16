import.defer("x").then(() => 1, e => console.log(e.message))
console.log(1)
