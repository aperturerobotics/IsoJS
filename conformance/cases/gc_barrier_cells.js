// Captured variables written while the collector marks in slices keep their
// newest values alive: a cell write and an upvalue write each meet the barrier.
function main() {
  let held = { n: 0 }
  const keep = []
  const bump = () => { held = { n: held.n + 1, pad: [held.n] } }
  for (let i = 0; i < 60000; i++) {
    held = { n: held.n + 1, pad: [i] }
    bump()
    if (i % 5000 === 0) keep.push(held)
  }
  return [held.n, held.pad[0], keep.length, keep[3].n]
}
main()
