function g() { let r; try { r = y } catch (e) { r = e.name } let y = 1; const h = () => y; return [r, h()] }
g()
