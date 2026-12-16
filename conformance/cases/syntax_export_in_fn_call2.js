function f() { export default 1 }
try { f() } catch (e) { console.log(e.name) }
