// A fused local[i] or local[i + k] access takes the key i + k would: a string
// index concatenates, a BigInt index fails, and an object converts once.
const out = []
function g0(a, i) { const v = a[i]; return v }
function g(a, i) { return a[i + 1] }
function h(a, i) { const v = a[i + 1]; return v }
function k(a, i) { a[i + 1] = 'set'; return a }
function u(a, i) { a[i + 1] += 'u'; return a }
function m(a, i) { return a[i] }
out.push(g0({ name: 'n' }, 'name'), g0([7], '0'), g0({ NaN: 'nan', x: 'x' }, 'x'), m({ q: 1 }, 'q'))
const o = { "01": 'concat', 1: 'numeric' }
out.push(g(o, "0"), h(o, "0"), JSON.stringify(k({}, "0")), JSON.stringify(u({ "01": 'a', 1: 'b' }, "0")))
out.push(g([5, 6, 7], 1), h([5, 6, 7], 0), JSON.stringify(k([0], 0)))
try { out.push(g([5, 6], 1n)) } catch (e) { out.push("E:" + String(e)) }
try { out.push(h([5, 6], 1n)) } catch (e) { out.push("E:" + String(e)) }
const vo = { valueOf() { out.push('vo'); return 0 } }
out.push(g([5, 6], vo))
return out
