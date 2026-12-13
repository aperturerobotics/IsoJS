// known-broken: RegExp.prototype flags and source on the prototype, getter messages
const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } }
// RegExp flag accessors, the flags string order, and match indices.
const r = new RegExp('a', 'ygvsmid')
console.log(r.flags, r.hasIndices, r.global, r.ignoreCase, r.multiline, r.dotAll, r.unicodeSets, r.sticky, r.unicode)
const m = /(?<x>b)(c)?/d.exec('abc')
console.log(JSON.stringify(m.indices), JSON.stringify(m.indices.groups), m.input, m.index)
console.log(t(() => new RegExp('a', 'uv')), t(() => new RegExp('a', 'gg')), t(() => Object.getOwnPropertyDescriptor(RegExp.prototype, 'flags').get.call({ global: true, sticky: 1 })))
console.log(t(() => RegExp.prototype.global), t(() => RegExp.prototype.flags), t(() => RegExp.prototype.source))
