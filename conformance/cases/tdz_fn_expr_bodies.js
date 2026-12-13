// Function expression and arrow bodies hoist their let bindings.
const fe = function () {
  const get = () => v
  let r
  try { get() } catch (e) { r = e.message }
  let v = 1
  return [r, get()]
}
const ar = () => {
  const get = () => w
  let r
  try { get() } catch (e) { r = e.message }
  let w = 2
  return [r, get()]
}
return [fe(), ar()]
