const out = []
try { out.push(typeof arguments) } catch (e) { out.push(String(e)) }
const k = () => typeof arguments
try { out.push(k()) } catch (e) { out.push(String(e)) }
function g(a, b = () => arguments.length) { return b() }
out.push(g(1, undefined, 3))
function h(x) { const y = () => x; x = 5; return [arguments[0], y()] }
out.push(h(1))
function t() { return typeof arguments }
out.push(t())
return out
