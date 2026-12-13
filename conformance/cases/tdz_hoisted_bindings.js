// A function declared before a let in its block shares the let's binding.
let r = []
{
  function get() { return v }
  function set(n) { v = n }
  try { get() } catch (e) { r.push(e.name) }
  try { set(1) } catch (e) { r.push(e.name) }
  let v = 2
  r.push(get())
  set(3)
  r.push(v)
}
const make = () => K
class K { static n = 7 }
r.push(make().n)
for (let i = 0; i < 2; i++) {
  const g = () => w
  let w = i * 10
  r.push(g())
}
switch (2) {
  case 1: let s = 'one'
  case 2: try { s } catch (e) { r.push(e.name) }
  case 3: try { s = 'set' } catch (e) { r.push(e.message) }
}
const c = 1
try { (() => { c = 2 })() } catch (e) { r.push(e.message) }
let outer = 'o'
{
  const f = () => outer
  try { f() } catch (e) { r.push(e.message) }
  let outer = 'i'
  r.push(f())
}
return r
