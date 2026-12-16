// JSON.stringify's own keys when an object mixes index keys in late, holds a
// lone non-enumerable or symbol key, or has many deleted keys; and the
// escapes of a string that holds a lone surrogate.
function main() {
  const out = []
  const t = (f) => { try { out.push(f()) } catch (e) { out.push(e.name + ': ' + e.message) } }
  t(() => JSON.stringify(Object.defineProperty({}, 'h', { value: 1 })))
  t(() => JSON.stringify({ [Symbol.iterator]: 1 }))
  t(() => { const o = { b: 1, a: 2 }; o[3] = 'x'; o[1] = 'y'; return JSON.stringify(o) })
  t(() => { const o = { b: 1, a: 2, c: 3 }; Object.defineProperty(o, 'd', { value: 4 }); o[0] = 0; return JSON.stringify(o) })
  t(() => { const o = {}; for (let i = 0; i < 80; i++) o['k' + i] = i; for (let i = 0; i < 78; i++) delete o['k' + i]; o[5] = 5; return JSON.stringify(o) })
  t(() => { const o = {}; for (let i = 0; i < 80; i++) o['k' + i] = i; for (let i = 0; i < 78; i++) delete o['k' + i]; Object.defineProperty(o, 'z', { value: 1 }); o[Symbol.toStringTag] = 1; return JSON.stringify(o) })
  t(() => JSON.stringify({ a: 1, b: 2, 7: 3 }, ['b', '7', 'a', 'zz']))
  t(() => JSON.stringify('\ud800"\\\n\r\t\b\f\x01\x1fé😀'))
  t(() => JSON.stringify({ ['\udc00\n']: '\ud800\t' }))
  return out
}
main()
