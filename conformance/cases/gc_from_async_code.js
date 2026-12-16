// A collection after Array.fromAsync has loaded its built-in code: the code's
// names stay alive, and a later call still runs it.
async function main() {
  const a = await Array.fromAsync([1, Promise.resolve(2), 3])
  let held = { n: 0 }
  for (let i = 0; i < 120000; i++) held = { n: held.n + 1, pad: [i] }
  const b = await Array.fromAsync({ length: 2, 0: 'x', 1: 'y' }, (v, i) => v + i)
  return [a, held.n, b]
}
main()
