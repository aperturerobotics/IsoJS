try { for (const x of { [Symbol.iterator]: 5 }) {} } catch (e) { console.log(e.name, e.message) }
try { for (const x of { [Symbol.iterator]() { return 5 } }) {} } catch (e) { console.log(e.name, e.message) }
try { for (const x of { [Symbol.iterator]() { return { next: 5 } } }) {} } catch (e) { console.log(e.name, e.message) }
try { for (const x of { [Symbol.iterator]() { return { next() { return 5 } } } }) {} } catch (e) { console.log(e.name, e.message) }
try { for (const x of { [Symbol.iterator]() { return { get next() { throw new Error("gn") } } } }) {} } catch (e) { console.log(e.name, e.message) }
try { for (const x of { [Symbol.iterator]() { return { next() { return { get done() { throw new Error("gd") } } } } } }) {} } catch (e) { console.log(e.name, e.message) }
try { for (const x of { [Symbol.iterator]() { return { next() { return { done: false, get value() { throw new Error("gv") } } } } } }) {} } catch (e) { console.log(e.name, e.message) }
try { for (const x of { get [Symbol.iterator]() { throw new Error("gi") } }) {} } catch (e) { console.log(e.name, e.message) }
try { console.log([...{ [Symbol.iterator]: 5 }]) } catch (e) { console.log(e.name, e.message) }
try { console.log([...{ [Symbol.iterator]() { return { next() { return 1 } } } }]) } catch (e) { console.log(e.name, e.message) }
try { console.log([...{ [Symbol.iterator]() { return { next: null } } }]) } catch (e) { console.log(e.name, e.message) }
try { console.log([...{ [Symbol.iterator]() { let i = 0; return { next() { return { done: i++ > 2, value: i } } } } }]) } catch (e) { console.log(e.name, e.message) }
try { console.log(Math.max(...{ [Symbol.iterator]() { let i = 0; return { next() { return { done: i++ > 2, get value() { return i * 2 } } } } } })) } catch (e) { console.log(e.name, e.message) }
try { const [a, b] = { [Symbol.iterator]() { return { next() { return { done: false, value: 1 } }, return() { return 5 } } } }; console.log(a, b) } catch (e) { console.log(e.name, e.message) }
try { const [a] = { [Symbol.iterator]() { return { next() { return { done: false, value: 1 } }, get return() { throw new Error("gr") } } } }; console.log(a) } catch (e) { console.log(e.name, e.message) }
try { for (const x of [1, 2]) { break } console.log(Array.from({ [Symbol.iterator]: undefined, length: 2, 0: "a" })) } catch (e) { console.log(e.name, e.message) }
try { function* g() { yield* { [Symbol.iterator]() { return { next(v) { return { done: v === 3, value: v } } } } } } const it = g(); it.next(1); console.log(it.next(2), it.next(3)) } catch (e) { console.log(e.name, e.message) }
try { function* g() { yield* { [Symbol.iterator]() { return { next() { return { done: false } }, throw: undefined, return() { return {} } } } } } const it = g(); it.next(); it.throw(new Error("t")) } catch (e) { console.log(e.name, e.message) }
try { function* g() { yield* { [Symbol.iterator]() { return { next() { return { done: false } }, return: 5 } } } } const it = g(); it.next(); it.return(1) } catch (e) { console.log(e.name, e.message) }
try { function* g() { yield* { [Symbol.iterator]() { return { next() { return { done: false } }, return() { return 5 } } } } } const it = g(); it.next(); it.return(1) } catch (e) { console.log(e.name, e.message) }
try { function* g() { yield* { [Symbol.iterator]() { return { next() { return { done: false } }, return() { return { done: true, value: 9 } } } } } } const it = g(); it.next(); console.log(it.return(1)) } catch (e) { console.log(e.name, e.message) }
