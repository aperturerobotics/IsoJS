function r(n) { return r(n + 1) + 1 }
try { r(0) } catch (e) { console.log(e.name, e.message) }
const b = r.bind(null)
function q() { return b(0) }
try { q() } catch (e) { console.log(e.name) }
