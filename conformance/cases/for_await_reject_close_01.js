// for await over a generator yielding a rejected promise closes the generator.
function* g() {
  try { yield 1; yield Promise.reject(new Error("bad")); yield 3 }
  finally { console.log("closed") }
}
try { for await (const x of g()) console.log(x) } catch (e) { console.log("caught", e.message) }
try { for await (const x of [1, Promise.reject(new Error("arr"))]) console.log(x) } catch (e) { console.log("caught", e.message) }
const plain = { [Symbol.iterator]() { let i = 0; return { next: () => ({ value: i++ ? Promise.reject(new Error("plain")) : 0, done: false }) } } }
try { for await (const x of plain) console.log(x) } catch (e) { console.log("caught", e.message) }
