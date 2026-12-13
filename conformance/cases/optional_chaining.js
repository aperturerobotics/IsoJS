const o = { a: { b() { return this.c }, c: 5 } }
return [o?.a?.b(), o.x?.y.z ?? 'u', o.a.b?.()]
