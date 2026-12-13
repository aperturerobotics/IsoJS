// known-broken: optional chains throw, skip short-circuit, and ?.() returns the receiver
const o = { a: { b() { return this.c }, c: 5 } }
return [o?.a?.b(), o.x?.y.z ?? 'u', o.a.b?.()]
