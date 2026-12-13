const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } }
// RegExp flag accessors, the flags string order, and match indices.
const r = new RegExp('a', 'ygvsmid')
console.log(r.flags, r.hasIndices, r.global, r.ignoreCase, r.multiline, r.dotAll, r.unicodeSets, r.sticky, r.unicode)
const m = /(?<x>b)(c)?/d.exec('abc')
console.log(JSON.stringify(m.indices), JSON.stringify(m.indices.groups), m.input, m.index)
console.log(t(() => new RegExp('a', 'uv')), t(() => new RegExp('a', 'gg')), t(() => Object.getOwnPropertyDescriptor(RegExp.prototype, 'flags').get.call({ global: true, sticky: 1 })))
console.log(t(() => RegExp.prototype.global), t(() => RegExp.prototype.flags), t(() => RegExp.prototype.source))
const g = (k, x) => t(() => Object.getOwnPropertyDescriptor(RegExp.prototype, k).get.call(x))
console.log(g('source', 1), g('global', 'x'), g('sticky', []), String(RegExp.prototype), t(() => RegExp.prototype.exec.call({}, 'a')), t(() => RegExp.prototype.toString.call({ source: 'a', flags: 'g' })))
