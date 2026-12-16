function f(a, i, v) { a[i + 1] = v; a[i] = v; return a }
console.log(f([0, 0, 0], 0, 1), f({}, 0, 2), f(new Uint8Array(3), 1, 300), f("s", 0, 1))
try { f(null, 0, 1) } catch (e) { console.log(e.message) }
const k = { toString() { return "z" } }
function g(a, k, v) { a[k] = v; return a }
console.log(g({}, k, 1), g([], 1.5, 2), g([], -1, 3))
