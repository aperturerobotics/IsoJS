const s = JSON.stringify([{ p: { q: 1, r: [1, { s: 2 }] } }, { p: { q: 2, z: 3 } }, { p: { r: 1 } }, { p: 1 }])
console.log(JSON.parse(s), JSON.parse('{"a":{"b":1},"c":{"b":2,"d":3}}'))
