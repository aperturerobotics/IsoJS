// known-broken: object rest captures defaults instead of remaining keys
const { a = 1, b: { c } = { c: 3 }, ...rest } = { x: 1, y: 2 }
return [a, c, rest]
