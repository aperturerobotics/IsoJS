// URL setters convert to text without calling program methods, and fail
// when an array cannot be joined; Headers refuses a primitive init.
const u = new URL("https://a.example/p?q=1")
for (const v of [Symbol.iterator, { toString() { throw new RangeError("no text") } }]) {
  try { u.pathname = v; console.log("set", u.href) } catch (e) { console.log(e.name, e.message) }
}
const sparse = []
sparse[4294967294] = 1
const wide = []
wide[20000000] = 1
const big = "x".repeat(9000000)
for (const [k, v] of [["pathname", sparse], ["search", wide], ["hash", [big, big]]]) {
  try { u[k] = v; console.log("set", u.href.length) } catch (e) { console.log(k, e.name, e.message) }
}
for (const init of [5, "a=b", true, Symbol.iterator, null]) {
  try { console.log([...new Headers(init)].length) } catch (e) { console.log(e.name, e.message) }
}
// Buffer reads arrays the same way.
for (const f of [() => Buffer.from(sparse), () => Buffer.concat(wide), () => Buffer.from({ type: "Buffer", data: wide })]) {
  try { console.log(f().length) } catch (e) { console.log(e.name, e.message) }
}
const small = []
small[3] = 7
console.log(Buffer.from(small).join(), Buffer.concat([Buffer.from([1])]).length)
// A built-in object that is not iterable is no record of names either.
for (const init of [new Date(0), /a/, Promise.resolve(1), new URL("https://b.example/")]) {
  for (const C of [Headers, URLSearchParams]) {
    try { console.log(C.name, [...new C(init)].length) } catch (e) { console.log(C.name, e.name, e.message) }
  }
}
