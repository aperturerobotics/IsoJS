// known-broken: creating a cyclic object is allowed; psychoscript rejects it
const o = {}
o.self = o
try { JSON.stringify(o); return 'no' } catch (e) { return e.name }
