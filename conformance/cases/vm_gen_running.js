function* g() { try { it.next() } catch (e) { yield e.message } }
const it = g()
console.log(it.next().value)
