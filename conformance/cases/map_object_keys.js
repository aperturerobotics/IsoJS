const m = new Map()
const k = {}
m.set(k, 1)
m.set({}, 2)
return [m.get(k), m.size]
