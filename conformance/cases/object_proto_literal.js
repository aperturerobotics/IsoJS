const o = { __proto__: { x: 1 } }
return [o.x, Object.keys(o)]
