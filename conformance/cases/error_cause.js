// known-broken: Error cause and toString missing
const e = new Error('m', { cause: 1 })
return [e.message, e.cause, e.name, String(e)]
