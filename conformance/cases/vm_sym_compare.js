const s = Symbol()
console.log(s == s, s === Object(s), Object(s) == s, [s].includes(s))
try { s < 1 } catch (e) { console.log(e.message) }
try { s + "" } catch (e) { console.log(e.message) }
