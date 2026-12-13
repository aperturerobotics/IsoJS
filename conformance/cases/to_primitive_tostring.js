// known-broken: ToPrimitive never calls toString
const o = { toString() { return 'S' } }
return `${o}` + String(o)
