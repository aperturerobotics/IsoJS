// A fused local arithmetic store computes what the unfused operator would:
// a string concatenates, BigInts compute or refuse to mix, and an object
// converts once.
const out = []
function t(f) { try { out.push(f()) } catch (e) { out.push("E:" + String(e).slice(0, 50)) } }
t(() => { let x = "a"; x += 1; return x })
t(() => { let x = "a"; x = x + 1; return x })
t(() => { let x = "a"; x -= 1; return x })
t(() => { let x = 1n; x += 1; return String(x) })
t(() => { let x = "a"; let y = x + 1; return y })
t(() => { let x = "5"; let y = x - 1; return y })
t(() => { let x = "5"; let y = x * 2; return y })
t(() => { let x = 2n; let y = x * 2; return String(y) })
t(() => { let x = "a", z = 0; for (let i = 0; i < 2; i++) { x += 1 } return x })
t(() => { let x = { valueOf() { return 3 } }; x += 1; return x })
t(() => { let x = [1]; x += 1; return x })
t(() => { let x = "a"; x++; return x })
t(() => { let x = 2n, y = 3n; let z = x * y; return String(z) })
t(() => { let x = 7n, y = 2n; let z = x - y; return String(z) })
t(() => { let x = 7n, y = 2n; let z = x / y; return String(z) })
t(() => { let x = "4"; let z = 10 - x; return z })
t(() => { let x = 3n; let z = 6 * x; return String(z) })
t(() => { let n = 0; let x = { valueOf() { n++; return 4 } }; let z = x / 2; return [z, n] })
t(() => { let x = Symbol("s"); let z = x * 2; return z })
return out
