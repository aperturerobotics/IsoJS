// host: fixture
// A namespace path converts to a number without program code as NaN, as the
// built-ins that skip program conversions read it.
const n = host.ns.a
console.log(String.fromCharCode(n).charCodeAt(0), [...Buffer.from([n, 2])].join())
const r = /a/g
r.lastIndex = n
console.log(r.lastIndex, r.test("a"))
const t = new Uint8Array(2)
t.set([1], n)
console.log(t.join(), [3, 1, 2].sort(() => n).join())
const arr = [1, 2]
try { arr.length = n } catch (e) { console.log(e.name, e.message) }
