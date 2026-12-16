// The program result crosses an object's keys in JavaScript order: index
// keys first, ascending, then the others as they were added, as
// psychoscript's own_entries reads own_keys once any key is an index.
function main() {
  const a = { b: 1 }
  a[1] = 2
  const e = new Error('m')
  e.z = 1
  e[0] = 'i'
  const d = {}
  for (let i = 0; i < 40; i++) d['k' + i] = i
  for (let i = 0; i < 38; i++) delete d['k' + i]
  d[7] = 'seven'
  d[3] = 'three'
  return [a, { b: 1, 2: 'x', a: 0, 1: 'y' }, { only: 1 }, { 5: 'x' }, e, d]
}
main()
