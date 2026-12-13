// known-broken: Object.getOwnPropertyDescriptor missing
const d = Object.getOwnPropertyDescriptor(Math, "PI")
const o = { a: 1 }
const e = Object.getOwnPropertyDescriptor(o, "a")
return [d.writable, d.enumerable, d.configurable, e.value, e.writable, e.enumerable, Object.getOwnPropertyDescriptor(o, "b")]
