const ta = new Uint8Array([1, 2, 3, 4, 5])
console.log(ta.with(-0.5, 9).join())
console.log(ta.with(1.7, 9).join())
console.log(ta.with(undefined, 9).join())
console.log(ta.with("x", 9).join())
console.log(ta.with(NaN, 9).join())
try { ta.with(-5.5, 1) } catch (e) { console.log(e.name, e.message) }
try { ta.with(5, 1) } catch (e) { console.log(e.name, e.message) }
const i16 = new Int16Array([1, 2, 3])
console.log(i16.with(-0.5, 9).join())
