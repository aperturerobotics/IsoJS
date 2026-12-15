// Map, Set and Array.prototype.push hand their argument values back to the
// VM's argument slab when they return. Arguments kept by an earlier native
// call (bind) must still read the values they were given.
const f = function (a, b) { return a + ',' + b }.bind(null, 'x', 'y')
const m = new Map()
for (let i = 0; i < 300; i++) m.set('k' + i, i)
const g = function (a) { return a }.bind(null, 'kept')
const s = new Set()
const arr = []
for (let i = 0; i < 300; i++) { s.add(i); arr.push(i, -i); m.has('k' + i) }
return [f(), g(), m.get('k299'), s.has(299), arr.length, arr[599]].join(' ')
