function foo(a, b) {}
function args() { return arguments }
console.table([foo, Object.create(foo), args(7, 8), Object.create(args(7, 8)), Object.create([5, 6]), {n: 1}], ['name', 'length', '0', '1'])
