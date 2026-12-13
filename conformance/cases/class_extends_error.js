// known-broken: class construction unsupported
class E extends Error { constructor(m) { super(m); this.name = 'E' } }
const e = new E('x')
return [String(e), e instanceof E, e instanceof Error, e.message]
