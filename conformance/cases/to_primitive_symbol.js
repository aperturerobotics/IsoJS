// known-broken: Symbol global missing
const tryIt = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } };
return [
tryIt(() => ({ [Symbol.toPrimitive](h) { return h } }) + ''),
tryIt(() => `${{ [Symbol.toPrimitive](h) { return h } }}`),
tryIt(() => +{ [Symbol.toPrimitive](h) { return h === 'number' ? 5 : 0 } }),
]
