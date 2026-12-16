function g() { const h = () => x; try { h() } catch (e) { console.log(e.name) } let x = 1; return h() }
console.log(g())
