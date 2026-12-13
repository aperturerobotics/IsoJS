const o = {}
Object.defineProperty(o, 'x', { value: 1 })
o.x = 2
return [o.x, Object.keys(o)]
