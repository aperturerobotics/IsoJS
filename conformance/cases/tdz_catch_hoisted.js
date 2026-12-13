// A closure in a catch body made before a let shares its binding.
let r = []
try { throw 1 } catch (e) {
  const f = () => k
  try { f() } catch (x) { r.push(x.message) }
  let k = e + 1
  r.push(f())
}
return r
