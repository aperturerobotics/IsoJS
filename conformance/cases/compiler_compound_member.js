const o = { a: 8 }
o.a /= 2
o.a <<= 1
o.a **= 2
o.a >>>= 1
o.a ??= 3
o.a ||= 4
o.a &&= 5
o.a %= 3
o.a |= 8
o.a ^= 1
o.a &= 15
o.a >>= 1
console.log(o.a)
