function f() { export const a = 1 }
try { f() } catch (e) { console.log(String(e)) }
