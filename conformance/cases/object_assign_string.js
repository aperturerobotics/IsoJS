// known-broken: Object.assign skips string sources
return Object.assign({}, null, { a: 1 }, 'hi')
