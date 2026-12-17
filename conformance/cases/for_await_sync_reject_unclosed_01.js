// Async-from-sync steps whose value rejects without closing the iterator: a
// done step, and the iterator's own return.
const done = { [Symbol.iterator]() { return { next: () => ({ value: Promise.reject(new Error("done value")), done: true }), return() { console.log("not closed"); return {} } } } }
try { for await (const x of done) console.log(x) } catch (e) { console.log("caught", e.message) }
const ret = { [Symbol.iterator]() { return { next: () => ({ value: 1, done: false }), return: () => ({ value: Promise.reject(new Error("return value")), done: true }) } } }
try { for await (const x of ret) { console.log(x); break } } catch (e) { console.log("caught", e.message) }
