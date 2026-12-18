// A method load on a primitive reads its realm prototype; the cached entry
// must follow replacement, deletion, getters and receivers of other kinds.
const out = []
const call = (x) => x.toString()
const trim = (s) => s.trim()
for (let i = 0; i < 4; i++) out.push(trim("  a" + i + "  "))
const saved = String.prototype.trim
String.prototype.trim = function () { return "patched:" + this }
out.push(trim(" b "))
delete String.prototype.trim
try { out.push(trim(" c ")) } catch (e) { out.push(e.constructor.name) }
Object.defineProperty(String.prototype, "trim", { get() { return () => "getter" }, configurable: true })
out.push(trim(" d "))
Object.defineProperty(String.prototype, "trim", { value: saved, writable: true, configurable: true, enumerable: false })
out.push(trim(" e "))
for (const x of ["s", 12, true, 1.5, Symbol.iterator, 10n, "t", { toString() { return "obj" } }, [1, 2], "u", 7]) out.push(call(x))
const up = (s) => s.toUpperCase()
for (let i = 0; i < 3; i++) out.push(up("x" + i))
String.prototype.toUpperCase = () => "shadow"
out.push(up("y"))
const fix = (n) => n.toFixed(1)
for (let i = 0; i < 3; i++) out.push(fix(i + 0.25))
Number.prototype.toFixed = function () { return "nf" }
out.push(fix(3))
const own = (s) => s.hasOwnProperty("length")
out.push(own("abc"), own("abc"))
Object.prototype.hasOwnProperty = () => "op"
out.push(own("abc"))
const idx = (s) => s.at(0)
out.push(idx("hello"), idx("world"))
String.prototype.extra = function () { return this.length }
const ex = (s) => s.extra()
out.push(ex("abc"), ex("de"))
String.prototype.extra = 5
try { out.push(ex("x")) } catch (e) { out.push(e.constructor.name) }
console.log(JSON.stringify(out))
