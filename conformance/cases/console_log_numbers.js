// known-broken: console.log formats numbers with Go %g and keeps -0
console.log(2 ** 30, 0.1 + 0.2, 1e21, -0, 1 / 3)
