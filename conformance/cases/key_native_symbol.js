// A key whose conversion is a built-in returning a symbol: no program code
// runs, and the symbol is the key.
function main() {
  const out = []
  const t = (f) => { try { out.push(f()) } catch (e) { out.push(e.name + ': ' + e.message) } }
  const at = Array.prototype.at
  const k1 = { toString: at.bind([Symbol.iterator], 0) }
  const k2 = { [Symbol.toPrimitive]: at.bind([Symbol.toStringTag], 0) }
  const k3 = { valueOf: at.bind([Symbol.iterator], 0), toString: null }
  t(() => { const { [k1]: it } = []; return typeof it })
  t(() => { const o = { [k1]: 1, [k2]: 'T' }; return [o[Symbol.iterator], String(o)] })
  t(() => { class C { static [k1] = 2; [k2]() { return 3 } } return [C[Symbol.iterator], typeof C.prototype[Symbol.toStringTag]] })
  t(() => { const o = {}; o[k1] = 4; o[k3] = 5; return [o[Symbol.iterator], k1 in o] })
  t(() => { const o = { get [k1]() { return 6 } }; return o[Symbol.iterator] })
  t(() => { class B { [Symbol.iterator]() { return 7 } } class D extends B { n() { return super[k1]() } } return new D().n() })
  t(() => { const o = { [Symbol.iterator]: 8 }; delete o[k1]; return Symbol.iterator in o })
  t(() => { const o = { [Symbol.iterator]: 9 }; return [o?.[k1], Object.hasOwn(o, k1), o.hasOwnProperty(k2)] })
  t(() => { const k = { toString: at.bind([{}], 0) }; return { [k]: 1 } })
  t(() => { const k = { toString: Math.max }; return { [k]: 1 } })
  return out
}
main()
