// A nullish optional link skips the rest of its chain and keeps receivers.
const o = { a: { b() { return this.c }, c: 5 }, f(...xs) { return xs.length } }
let calls = 0
const count = () => { calls++; return 'k' }
return [
  o.x?.y.z.w, o.x?.[count()], o.x?.(count()), calls,
  o.a.b?.(), o.a?.b?.(), o?.a.nope?.(1, 2), o.f?.(...[1, 2]), o.a.b?.call(o.a),
  (o.x?.y) ?? 'p', [o?.x, o?.a?.c], delete o?.a.c, o.a.c,
  delete o.x?.y, delete null?.z,
]
