// Callbacks that call array methods, sort, iterator helpers and Map.forEach
// from inside other callbacks, at the same and at deeper native depths, and
// a throwing callback followed by more callbacks at its depth.
const out = []
const a = [3, 1, 2]
a.forEach((x, i) => {
  out.push(a.map(y => y * x + i).join())
  out.push([...a].sort((p, q) => [p].map(z => z - q)[0]).join())
})
let caught = 0
for (let k = 0; k < 3; k++) {
  try {
    a.forEach(x => { if (x === 2) throw new Error('stop ' + k) })
  } catch (e) {
    caught++
    out.push(e.message)
  }
  out.push(a.filter(x => x > k).join())
}
const it = [10, 20, 30].values().map(x => x + a.reduce((s, y) => s + y, 0))
out.push(String(it.next().value))
a.forEach(() => { out.push(String(it.next().value)) })
const m = new Map([[1, 'a'], [2, 'b']])
m.forEach((val, key) => {
  out.push(val + [key].flatMap(z => [z, a.some(y => y === z)]).join())
})
out.push(String(caught))
return out
